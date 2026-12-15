"""Exercise the Redis runner without Docker, Git or network access."""

from io import StringIO
import json
import os
from pathlib import Path
import subprocess
import unittest
from unittest.mock import patch
import uuid

from run_redis import ROOT, run


def events(output="", extra=()):
    suffixes = ("/P31", "/missing", "/mismatch", "/persistent", "/changedExpiry", "/lost", "")
    return "\n".join(json.dumps({"Action": "pass", "Test": "TestRedisPayment" + suffix, "Output": output})
                     for suffix in suffixes + extra)


class RedisRunnerTest(unittest.TestCase):
    def test_isolated_stack_credentials_and_redaction(self):
        ports = {"playground": 3010, "bank": 3011, "customer": 3012, "redis": 3013}
        overrides = dict(REDIS_ADDR="external", REDIS_WRITER_PASSWORD="external", REDISCLI_AUTH="external",
                         PLAYGROUND_REDIS_RUN_ID="external", PLAYGROUND_POSTGRES_URL="external",
                         STEPPORT_HTTPCLIENT__BASEURL="external", COMPOSE_PROJECT_NAME="external",
                         NOTIFICATION_URL="external")

        def command(args, *, env, **kwargs):
            self.assertNotIn("external", env.values())
            if args[0] == "go":
                return subprocess.CompletedProcess(args, 0, events(" ".join(env.values())), env["REDIS_ADDR"])
            self.assertEqual(json.loads(kwargs["input"])["services"], {"redis": {"ports": ["127.0.0.1:0:6379"]}})
            address = f"127.0.0.1:{ports[args[-2]]}" if "port" in args else ""
            return subprocess.CompletedProcess(args, 0, address, env["PLAYGROUND_REDIS_WRITER_PASSWORD"])

        with patch.dict(os.environ, overrides, clear=True), patch("subprocess.run", side_effect=command) as calls, \
                patch("sys.stdout", new_callable=StringIO) as output, patch("sys.stderr", new_callable=StringIO) as errors:
            run(Path("stack"))
        start, test = calls.call_args_list[0], calls.call_args_list[-2]
        stack, env = start.kwargs["env"], test.kwargs["env"]
        self.assertEqual(test.kwargs["cwd"], ROOT)
        self.assertIn("./acceptance/redis", test.args[0])
        self.assertIn("^TestRedisPayment$", test.args[0])
        self.assertEqual(stack["BANK_TIMEOUT"], "2s")
        for port in ("BANK_PORT", "CUSTOMER_PORT", "PLAYGROUND_PORT"):
            self.assertEqual(stack[port], "0")
        self.assertEqual(uuid.UUID(stack["PLAYGROUND_REDIS_RUN_ID"]).version, 4)
        credentials = {stack[f"PLAYGROUND_REDIS_{role}_PASSWORD"] for role in ("WRITER", "READER", "FIXTURE")}
        self.assertEqual(len(credentials), 3)
        self.assertEqual(env, {
            "APP_URL": "http://127.0.0.1:3010", "BANK_URL": "http://127.0.0.1:3011",
            "CUSTOMER_URL": "http://127.0.0.1:3012", "PLAYGROUND_TOKEN": stack["PLAYGROUND_TOKEN"],
            "REDIS_ADDR": "127.0.0.1:3013", "REDIS_RUN_ID": stack["PLAYGROUND_REDIS_RUN_ID"],
            "REDIS_READER_PASSWORD": stack["PLAYGROUND_REDIS_READER_PASSWORD"],
            "REDIS_FIXTURE_PASSWORD": stack["PLAYGROUND_REDIS_FIXTURE_PASSWORD"],
        })
        logs = output.getvalue() + errors.getvalue() + str([call.args for call in calls.call_args_list])
        for value in credentials | set(env.values()):
            self.assertNotIn(value, logs)

    def test_compose_errors_do_not_carry_credentials(self):
        def command(args, *, env, **kwargs):
            if "up" in args:
                return subprocess.CompletedProcess(args, 1, env["PLAYGROUND_REDIS_WRITER_PASSWORD"],
                                                   env["PLAYGROUND_REDIS_FIXTURE_PASSWORD"])
            return subprocess.CompletedProcess(args, 0, "", "")

        with patch("subprocess.run", side_effect=command), patch("sys.stderr", new_callable=StringIO) as errors:
            with self.assertRaises(subprocess.CalledProcessError) as failure:
                run(Path("stack"))
            self.assertEqual(failure.exception.stdout, "[redacted]")
            self.assertEqual(failure.exception.stderr, "[redacted]")
            self.assertEqual(errors.getvalue(), "[redacted]")

    def test_cleanup_after_partial_start_interruption_or_incomplete_suite(self):
        for failure, error in (("up", subprocess.CalledProcessError), ("port", RuntimeError),
                               ("timeout", subprocess.TimeoutExpired), ("interrupt", KeyboardInterrupt),
                               ("skip", RuntimeError), ("missing", RuntimeError), ("duplicate", RuntimeError),
                               ("go", subprocess.CalledProcessError)):
            def command(args, **kwargs):
                if args[0] == "go":
                    if failure == "timeout":
                        raise subprocess.TimeoutExpired(args, kwargs["timeout"])
                    if failure == "interrupt":
                        raise KeyboardInterrupt
                    result = events(extra=("/lost",)) if failure == "duplicate" else json.dumps({
                        "Action": "skip" if failure == "skip" else "pass", "Test": "TestRedisPayment",
                    })
                    return subprocess.CompletedProcess(args, int(failure == "go"), result, "")
                address = "external:6379" if "redis" in args and failure == "port" else "127.0.0.1:3100"
                return subprocess.CompletedProcess(args, int(failure == "up" and "up" in args), address, "")

            with self.subTest(failure=failure), patch("subprocess.run", side_effect=command) as calls:
                with self.assertRaises(error):
                    run(Path("stack"))
                projects = set()
                for call in calls.call_args_list:
                    self.assertGreater(call.kwargs["timeout"], 0)
                    args = call.args[0]
                    if args[0] == "docker":
                        self.assertIn("compose.redis.yaml", args)
                        projects.add(args[args.index("-p") + 1])
                self.assertEqual(len(projects), 1)
                self.assertRegex(projects.pop(), r"^stepport-redis-[a-f0-9]{32}$")
                self.assertEqual(calls.call_args.args[0][-4:], ["down", "--volumes", "--rmi", "local"])
