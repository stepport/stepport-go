"""Exercise the PostgreSQL runner without Docker, Git or network access."""

from io import StringIO
import json
import os
from pathlib import Path
import subprocess
import unittest
from unittest.mock import patch

from run_postgresql import ROOT, run


def events(output="", failure=None):
    payment = ["P30", "missing", "duplicate", "mismatch"]
    history = ["P82", "P83", "missing", "extra", "swapped", "altered", "lostMultiplicity", "null",
               "wrongType", "emptyType", "denied", "interrupted"]
    wait = ["P85", "delayed", "timeout", "cancelled"]
    if failure == "missing":
        wait.remove("cancelled")
    if failure == "duplicate":
        history.append("P82")
    if failure == "extra":
        history.append("unexpected")
    results = []
    for suite, cases in (("TestPostgreSQLPayment", payment), ("TestPostgreSQLHistory", history),
                         ("TestPostgreSQLWait", wait)):
        for case in cases:
            results.append({"Action": "pass", "Test": f"{suite}/{case}", "Output": output})
        results.append({"Action": "pass", "Test": suite})
    if failure == "skip":
        results.append({"Action": "skip", "Test": "TestPostgreSQLHistory/other"})
    return "\n".join(json.dumps(result) for result in results)


class PostgreSQLRunnerTest(unittest.TestCase):
    def test_isolated_stack_and_reader_credentials(self):
        ports = {"playground": 3010, "bank": 3011, "customer": 3012, "postgres": 3013}
        overrides = dict(PGHOST="external", PGUSER="external", POSTGRES_READER_URL="external",
                         PLAYGROUND_POSTGRES_URL="external", STEPPORT_HTTPCLIENT__BASEURL="external",
                         COMPOSE_PROJECT_NAME="external", NOTIFICATION_URL="external", REDIS_ADDR="external",
                         REDISCLI_AUTH="external", REDIS_READER_PASSWORD="external")

        def command(args, *, env, **kwargs):
            self.assertFalse(any(env.get(key) == "external" for key in overrides))
            if args[0] == "go":
                result = events(" ".join(env.values()))
                return subprocess.CompletedProcess(args, 0, result, env["POSTGRES_ADMIN_URL"])
            self.assertEqual(json.loads(kwargs["input"])["services"],
                             {"postgres": {"ports": ["127.0.0.1:0:5432"]}})
            result = f"127.0.0.1:{ports[args[-2]]}\n" if "port" in args else ""
            return subprocess.CompletedProcess(args, 0, result, env["PLAYGROUND_WRITER_PASSWORD"])

        with patch.dict(os.environ, overrides, clear=True), patch("subprocess.run", side_effect=command) as calls, \
                patch("sys.stdout", new_callable=StringIO) as output, \
                patch("sys.stderr", new_callable=StringIO) as errors:
            run(Path("stack"))
            run(Path("stack"))
        start, again = [call for call in calls.call_args_list if "up" in call.args[0]]
        tests = [call for call in calls.call_args_list if call.args[0][0] == "go"]
        self.assertEqual(len(tests), 2)
        test = tests[0]
        stack, env = start.kwargs["env"], test.kwargs["env"]
        self.assertEqual(test.kwargs["cwd"], ROOT)
        self.assertIn("./acceptance/postgresql", test.args[0])
        self.assertIn("^TestPostgreSQL(Payment|History|Wait)$", test.args[0])
        self.assertIn("-race", test.args[0])
        self.assertIn("-tags=acceptance", test.args[0])
        first, second = start.args[0], again.args[0]
        self.assertNotEqual(first[first.index("-p") + 1], second[second.index("-p") + 1])
        self.assertEqual(env["APP_URL"], "http://127.0.0.1:3010")
        self.assertEqual(env["BANK_URL"], "http://127.0.0.1:3011")
        self.assertEqual(env["CUSTOMER_URL"], "http://127.0.0.1:3012")
        self.assertEqual(env["POSTGRES_READER_URL"], "postgres://payment_reader:" +
                         stack["PLAYGROUND_READER_PASSWORD"] + "@127.0.0.1:3013/payments?sslmode=disable")
        self.assertEqual(env["POSTGRES_ADMIN_URL"], "postgres://postgres:" +
                         stack["PLAYGROUND_DB_PASSWORD"] + "@127.0.0.1:3013/payments?sslmode=disable")
        self.assertNotIn("PLAYGROUND_WRITER_PASSWORD", env)
        for key in ("CUSTOMER_PORT", "BANK_PORT", "PLAYGROUND_PORT"):
            self.assertEqual(stack[key], "0")
        logs = output.getvalue() + errors.getvalue() + str([call.args for call in calls.call_args_list])
        self.assertNotIn("postgres://", logs)
        self.assertNotIn("127.0.0.1:", logs)
        for key in ("PLAYGROUND_TOKEN", "PLAYGROUND_DB_PASSWORD", "PLAYGROUND_READER_PASSWORD",
                    "PLAYGROUND_WRITER_PASSWORD"):
            self.assertNotIn(stack[key], logs)
            self.assertNotIn(again.kwargs["env"][key], logs)
            self.assertNotEqual(stack[key], again.kwargs["env"][key])

    def test_compose_failures_hide_credentials_and_ports(self):
        def command(args, *, env, **kwargs):
            if "up" in args:
                return subprocess.CompletedProcess(args, 1, env["PLAYGROUND_WRITER_PASSWORD"],
                                                   env["PLAYGROUND_READER_PASSWORD"] + "@127.0.0.1:5432")
            return subprocess.CompletedProcess(args, 0, "", "")

        with patch("subprocess.run", side_effect=command), patch("sys.stderr", new_callable=StringIO) as errors:
            with self.assertRaises(subprocess.CalledProcessError) as caught:
                run(Path("stack"))
        self.assertEqual(caught.exception.stdout, "[redacted]")
        self.assertEqual(caught.exception.stderr, "[redacted]@[redacted]")
        self.assertEqual(errors.getvalue(), "[redacted]@[redacted]")

    def test_scoped_cleanup_even_after_partial_start_timeout_and_skipped_tests(self):
        for failure, expected in (("up", subprocess.CalledProcessError), ("port", RuntimeError),
                                  ("timeout", subprocess.TimeoutExpired), ("skip", RuntimeError),
                                  ("missing", RuntimeError), ("duplicate", RuntimeError),
                                  ("extra", RuntimeError), ("interrupt", KeyboardInterrupt),
                                  ("go", subprocess.CalledProcessError)):
            def command(args, **kwargs):
                if "up" in args and failure == "up":
                    return subprocess.CompletedProcess(args, 1, "", "")
                if args[0] == "go":
                    if failure == "timeout":
                        raise subprocess.TimeoutExpired(args, kwargs["timeout"], b"secret", b"secret")
                    if failure == "interrupt":
                        raise KeyboardInterrupt
                    return subprocess.CompletedProcess(args, int(failure == "go"), events(failure=failure), "")
                address = "external:5432" if failure == "port" else "127.0.0.1:3100"
                return subprocess.CompletedProcess(args, 0, address, "")

            with self.subTest(failure=failure), patch("subprocess.run", side_effect=command) as calls:
                with self.assertRaises(expected) as caught:
                    run(Path("stack"))
                if failure == "timeout":
                    self.assertIsNone(caught.exception.stdout)
                    self.assertIsNone(caught.exception.stderr)
                projects = set()
                for call in calls.call_args_list:
                    self.assertGreater(call.kwargs["timeout"], 0)
                    args = call.args[0]
                    if args[0] == "docker":
                        self.assertIn("compose.postgresql.yaml", args)
                        projects.add(args[args.index("-p") + 1])
                self.assertEqual(len(projects), 1)
                self.assertRegex(projects.pop(), r"^stepport-postgres-[a-f0-9]{32}$")
                self.assertEqual(calls.call_args.args[0][-4:], ["down", "--volumes", "--rmi", "local"])
