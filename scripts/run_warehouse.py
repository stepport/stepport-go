"""Run an external Go consumer in two independent warehouse virtual hosts."""

from concurrent.futures import ThreadPoolExecutor
import json
import os
from pathlib import Path
import re
import secrets
import shutil
import signal
import subprocess
import tempfile
import time

from compose_checks import cancel_run, check_removed
from rabbitmq_fixture import BROKER
from run_payment import ROOT

MODULE = "github.com/stepport/stepport-go"
CASES = ("observerOnly", "standalone", "existing", "wrongCorrelation", "lateDuplicate",
         "unroutable", "noEffect", "direct", "directWrongCorrelation", "directLateDuplicate",
         "directUnroutable", "directNoEffect", "crossScope", "cancel")
PRIVATE = ("PRIVATE-SKU", "PRIVATE-ORIGIN", "PRIVATE-BATCH", "amqp://", "amqps://")


def topology():
    """Declare routes before either suite starts. Observers may own only generated queues."""
    data = {key: [] for key in ("vhosts", "users", "permissions", "exchanges", "queues", "bindings")}
    scopes = []
    for number in (1, 2):
        vhost = "warehouse-" + secrets.token_hex(16)
        data["vhosts"].append(dict(name=vhost))
        accounts = {}
        for role, configure, write, read in (
            ("observer", r"^amq\.gen-", r"^amq\.gen-", r"^(amq\.gen-.*|warehouse\.events)$"),
            ("app", "^$", r"^warehouse\.events$", r"^stock\.reservations$"),
            ("command", "^$", r"^warehouse\.commands$", "^$"),
        ):
            user = f"{role}-{number}"
            password = secrets.token_hex(32)
            accounts[role] = (user, password)
            data["users"].append(dict(name=user, password=password, tags=[]))
            data["permissions"].append(dict(vhost=vhost, user=user, configure=configure, write=write, read=read))
        for exchange in ("warehouse.events", "warehouse.commands"):
            data["exchanges"].append(dict(vhost=vhost, name=exchange, type="direct", auto_delete=False,
                                          durable=True, internal=False, arguments={}))
        data["queues"].append(dict(vhost=vhost, name="stock.reservations", durable=True,
                                   auto_delete=False, arguments={"x-queue-type": "classic"}))
        data["bindings"].append(dict(vhost=vhost, source="warehouse.commands", destination="stock.reservations",
                                     destination_type="queue", routing_key="stock.reserve.v1", arguments={}))
        scopes.append((vhost, accounts))
    return data, scopes


def service():
    # Keep definitions in tmpfs and credentials out of files, images and arguments.
    start = """umask 077
printf '%s\\n' "$$WAREHOUSE_DEFINITIONS" > /var/lib/rabbitmq/definitions.json
unset WAREHOUSE_DEFINITIONS
printf '%s\\n' 'definitions.import_backend = local_filesystem' \
 'definitions.local.path = /var/lib/rabbitmq/definitions.json' \
 'max_message_size = 1048576' > /var/lib/rabbitmq/warehouse.conf
export RABBITMQ_CONFIG_FILE=/var/lib/rabbitmq/warehouse.conf
exec docker-entrypoint.sh rabbitmq-server"""
    ready = ('nc -z localhost 5672 && for host in "$$FIRST" "$$SECOND"; do '
             'rabbitmqctl --quiet list_queues -p "$$host" name | grep -qx stock.reservations || exit 1; done')
    return dict(image=BROKER, user="rabbitmq", ports=["127.0.0.1:0:5672"],
                tmpfs=["/var/lib/rabbitmq:uid=100,gid=101,mode=0700"],
                entrypoint=["/bin/sh", "-ec", start],
                environment=["WAREHOUSE_DEFINITIONS", "FIRST", "SECOND",
                             "RABBITMQ_SERVER_ADDITIONAL_ERL_ARGS=+S 2:2", "RABBITMQ_CTL_ERL_ARGS=+S 1:1"],
                healthcheck=dict(test=["CMD-SHELL", ready], interval="5s", timeout="12s", retries=16))


def invoke(command, cwd, env, label, timeout=180, *, check=True):
    try:
        result = subprocess.run(command, cwd=cwd, env=env, text=True, capture_output=True, timeout=timeout)
    except subprocess.TimeoutExpired:
        raise RuntimeError(f"{label} timed out") from None
    if check and result.returncode:
        # Never forward untrusted Compose diagnostics, Go panics or driver errors.
        raise RuntimeError(f"{label} failed with exit {result.returncode}")
    return result


def prepare(directory, env):
    shutil.copytree(ROOT / "scripts/testdata/warehouse", directory)
    cli = directory.parent / "stepport"
    invoke(["go", "build", "-o", cli, "./cmd/stepport"], ROOT, env, "CLI build")
    result = invoke([cli, "check", "--strict", "--catalogue", "rabbitmq"], directory,
                    dict(env, WAREHOUSE_URL="http://127.0.0.1:1"), "offline warehouse check", 30)
    if (result.stdout != "Checked 2 scenarios, 19 steps.\n" or "deferred:" not in result.stderr
            or any(value in result.stdout + result.stderr for value in PRIVATE)):
        raise RuntimeError("unexpected offline warehouse diagnostics")
    for args in (["mod", "init", "example.test/warehouse"],
                 ["mod", "edit", f"-require={MODULE}@v0.0.0", f"-replace={MODULE}={ROOT}"],
                 ["mod", "tidy"], ["mod", "verify"], ["test", "-buildvcs=false", "-race", "-run", "^$", "."]):
        invoke(["go", *args], directory, env, "warehouse module setup")


def verify_output(result, private):
    if any(value in result.stdout + result.stderr for value in (*PRIVATE, *private)):
        raise RuntimeError("sensitive warehouse diagnostic")
    expected = {"TestWarehouse", *("TestWarehouse/" + case for case in CASES)}
    elapsed = {}
    for line in result.stdout.splitlines():
        event = json.loads(line)
        if event["Action"] in ("skip", "fail"):
            name = event.get("Test")
            case = name if name in expected else "unknown"
            raise RuntimeError(f"skipped or failed warehouse test {case}")
        if event["Action"] == "pass" and "Test" in event:
            name = event["Test"]
            if name in elapsed or name not in expected:
                raise RuntimeError("unexpected warehouse case")
            elapsed[name] = event["Elapsed"]
    if result.returncode or elapsed.keys() != expected:
        raise RuntimeError("missing warehouse case")
    return elapsed


def run_stacks(directory, env):
    definitions, scopes = topology()
    project = "stepport-warehouse-" + secrets.token_hex(16)
    compose_file = directory.parent / "compose.yaml"
    compose_file.write_text(json.dumps({"services": {"broker": service()}}), encoding="utf-8")
    stack = dict(env, WAREHOUSE_DEFINITIONS=json.dumps(definitions),
                 FIRST=scopes[0][0], SECOND=scopes[1][0])
    private = [scope[0] for scope in scopes] + [user["password"] for user in definitions["users"]]

    def compose(*args, timeout=35):
        return invoke(["docker", "compose", "-p", project, "-f", compose_file, *args], directory.parent,
                      stack, f"warehouse {args[0]}", timeout).stdout.strip()

    def trial(index):
        vhost, accounts = scopes[index]
        settings = dict(env, RABBITMQ_OTHER_VHOST=scopes[1 - index][0])
        for role, (user, password) in accounts.items():
            settings[f"RABBITMQ_{role.upper()}_URL"] = f"amqp://{user}:{password}@{address}/{vhost}"
        result = invoke(["go", "test", "-buildvcs=false", "-race", "-json", "-count=1", "-timeout=75s", "."],
                        directory, settings, "warehouse trials", 120, check=False)
        return verify_output(result, private)

    try:
        compose("up", "--wait", "--wait-timeout", "120", timeout=300)
        address = compose("port", "broker", "5672")
        if not re.fullmatch(r"127\.0\.0\.1:[1-9][0-9]{0,4}", address) or int(address.split(":")[1]) > 65535:
            raise RuntimeError("expected a warehouse loopback port")
        with ThreadPoolExecutor(max_workers=2) as pool:
            reports = list(pool.map(trial, (0, 1)))
        for scope in ("FIRST", "SECOND"):
            rows = json.loads(compose("exec", "-T", "broker", "sh", "-ec",
                                      f'rabbitmqctl --quiet list_queues -p "${scope}" '
                                      '--formatter=json name messages consumers'))
            if rows != [{"name": "stock.reservations", "messages": 0, "consumers": 0}]:
                raise RuntimeError("warehouse trial left queues, consumers or commands")
        for index, report in enumerate(reports, 1):
            existing = sum(report["TestWarehouse/" + name] for name in
                           ("existing", "wrongCorrelation", "lateDuplicate", "unroutable", "noEffect"))
            direct = sum(value for key, value in report.items() if key.startswith("TestWarehouse/direct"))
            print(f"Warehouse scope {index} passed {len(CASES)} cases in {report['TestWarehouse']:.2f}s. "
                  f"Five Godog trials took {existing:.2f}s and five direct trials took {direct:.2f}s.")
    finally:
        compose("down", "--volumes", timeout=90)
        check_removed(project, env)


def run():
    start = time.monotonic()
    env = {k: v for k, v in os.environ.items() if not k.startswith(
        ("STEPPORT_", "PLAYGROUND_", "RABBITMQ_", "AMQP_", "WAREHOUSE_", "COMPOSE_", "REDIS_", "POSTGRES_"))}
    env["GOWORK"] = "off"
    with tempfile.TemporaryDirectory(prefix="warehouse-") as temp:
        directory = Path(temp) / "consumer"
        prepare(directory, env)
        run_stacks(directory, env)
    print(f"Verified simultaneous external Go consumers and cleanup in {time.monotonic() - start:.1f}s.")


if __name__ == "__main__":
    signal.signal(signal.SIGTERM, cancel_run)
    run()
