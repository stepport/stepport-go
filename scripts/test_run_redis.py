"""Exercise the Redis runner without Docker, Git or network access."""

from io import StringIO
import json
import os
from pathlib import Path
import subprocess
import unittest
from unittest.mock import patch
import uuid

from run_redis import ROOT, run, run_profile


def events(reports, output="", *, failure=None):
    if reports:
        name = "TestRedisReports"
        cases = ["P78", "P79", "P80", "P81", "P84", "wrongID", "wrongCount", "changedExpiry", "wrongType",
                 "denied", "waitWrongID", "waitRecomputed", "waitMissing"]
    else:
        name = "TestRedisPayment"
        cases = ["P31", "missing", "mismatch", "persistent", "changedExpiry", "lost"]
    if failure == "duplicate":
        cases.append(cases[-1])
    if failure == "missing":
        cases.pop()
    if failure == "extra":
        cases.append("unexpected")
    results = [{"Action": "pass", "Test": f"{name}/{case}", "Output": output} for case in cases]
    results.append({"Action": "pass", "Test": name})
    if failure == "skip":
        results.append({"Action": "skip", "Test": name + "/other"})
    return "\n".join(json.dumps(result) for result in results)


class RedisRunnerTest(unittest.TestCase):
    def test_isolated_stack_credentials_and_redaction(self):
        ports = {"playground": 3010, "bank": 3011, "customer": 3012, "redis": 3013}
        overrides = dict(REDIS_ADDR="external", REDIS_WRITER_PASSWORD="external", REDISCLI_AUTH="external",
                         PLAYGROUND_REDIS_RUN_ID="external", PLAYGROUND_POSTGRES_URL="external",
                         PLAYGROUND_REPORT_REDIS_RUN_ID="external", PLAYGROUND_REPORT_REDIS_TTL_SECONDS="external",
                         STEPPORT_HTTPCLIENT__BASEURL="external", COMPOSE_PROJECT_NAME="external",
                         NOTIFICATION_URL="external")

        def command(args, *, env, **kwargs):
            self.assertNotIn("external", env.values())
            if args[0] == "go":
                reports = "^TestRedisReports$" in args
                return subprocess.CompletedProcess(args, 0, events(reports, " ".join(env.values())), env["REDIS_ADDR"])
            self.assertEqual(json.loads(kwargs["input"])["services"], {"redis": {"ports": ["127.0.0.1:0:6379"]}})
            address = f"127.0.0.1:{ports[args[-2]]}" if "port" in args else ""
            return subprocess.CompletedProcess(args, 0, address, " ".join(env.values()))

        with patch.dict(os.environ, overrides, clear=True), patch("subprocess.run", side_effect=command) as calls, \
                patch("sys.stdout", new_callable=StringIO) as output, patch("sys.stderr", new_callable=StringIO) as errors:
            run(Path("stack"))
            run(Path("stack"))

        logs = output.getvalue() + errors.getvalue() + str([call.args for call in calls.call_args_list])
        projects, secrets = set(), set()
        self.assertEqual(len(calls.call_args_list), 4 * 7)
        for index in range(4):
            group = calls.call_args_list[index * 7:(index + 1) * 7]
            start, test, down = group[0], group[-2], group[-1]
            stack, env = start.kwargs["env"], test.kwargs["env"]
            prefix, other = "PLAYGROUND_REDIS_", "PLAYGROUND_REPORT_REDIS_"
            if index % 2:
                prefix, other = other, prefix
                self.assertEqual(stack[prefix + "TTL_SECONDS"], "120")
                self.assertIn("compose.redis-reports.yaml", start.args[0])
                self.assertIn("^TestRedisReports$", test.args[0])
            else:
                self.assertIn("compose.redis.yaml", start.args[0])
                self.assertIn("^TestRedisPayment$", test.args[0])
            self.assertFalse(any(key.startswith(other) for key in stack))
            self.assertIn("up", start.args[0])
            self.assertEqual(down.args[0][-4:], ["down", "--volumes", "--rmi", "local"])
            projects.add(start.args[0][start.args[0].index("-p") + 1])
            self.assertEqual(test.kwargs["cwd"], ROOT)
            self.assertIn("./acceptance/redis", test.args[0])
            self.assertEqual(stack["BANK_TIMEOUT"], "2s")
            for port in ("BANK_PORT", "CUSTOMER_PORT", "PLAYGROUND_PORT"):
                self.assertEqual(stack[port], "0")
            run_id = stack[prefix + "RUN_ID"]
            self.assertEqual(uuid.UUID(run_id).version, 4)
            secrets.update((stack["PLAYGROUND_TOKEN"], run_id))
            secrets.update(stack[prefix + role + "_PASSWORD"] for role in ("WRITER", "READER", "FIXTURE"))
            self.assertEqual(env, {
                "APP_URL": "http://127.0.0.1:3010", "BANK_URL": "http://127.0.0.1:3011",
                "CUSTOMER_URL": "http://127.0.0.1:3012", "PLAYGROUND_TOKEN": stack["PLAYGROUND_TOKEN"],
                "REDIS_ADDR": "127.0.0.1:3013", "REDIS_RUN_ID": run_id,
                "REDIS_READER_PASSWORD": stack[prefix + "READER_PASSWORD"],
                "REDIS_FIXTURE_PASSWORD": stack[prefix + "FIXTURE_PASSWORD"],
            })
            for value in env.values():
                self.assertNotIn(value, logs)
        self.assertEqual(len(projects), 4)
        self.assertEqual(len(secrets), 20)
        for value in secrets:
            self.assertNotIn(value, logs)

    def test_compose_errors_do_not_carry_credentials(self):
        for reports in (False, True):
            def command(args, *, env, **kwargs):
                if "up" in args:
                    prefix = "PLAYGROUND_REPORT_REDIS_" if reports else "PLAYGROUND_REDIS_"
                    return subprocess.CompletedProcess(args, 1, env[prefix + "WRITER_PASSWORD"],
                                                       env[prefix + "FIXTURE_PASSWORD"])
                return subprocess.CompletedProcess(args, 0, "", "")

            with patch("subprocess.run", side_effect=command), patch("sys.stderr", new_callable=StringIO) as errors:
                with self.assertRaises(subprocess.CalledProcessError) as failure:
                    run_profile(Path("stack"), reports=reports)
                self.assertEqual(failure.exception.stdout, "[redacted]")
                self.assertEqual(failure.exception.stderr, "[redacted]")
                self.assertEqual(errors.getvalue(), "[redacted]")

    def test_cleanup_after_partial_start_interruption_or_incomplete_suite(self):
        for reports in (False, True):
            for failure, error in (("up", subprocess.CalledProcessError), ("port", RuntimeError),
                                   ("timeout", subprocess.TimeoutExpired), ("interrupt", KeyboardInterrupt),
                                   ("skip", RuntimeError), ("missing", RuntimeError), ("duplicate", RuntimeError),
                                   ("extra", RuntimeError), ("go", subprocess.CalledProcessError)):
                with self.subTest(reports=reports, failure=failure):
                    self.check_cleanup(reports, failure, error)

    def check_cleanup(self, reports, failure, error):
        def command(args, **kwargs):
            if args[0] == "go":
                if failure == "timeout":
                    raise subprocess.TimeoutExpired(args, kwargs["timeout"], b"secret", b"secret")
                if failure == "interrupt":
                    raise KeyboardInterrupt
                return subprocess.CompletedProcess(args, int(failure == "go"), events(reports, failure=failure), "")
            address = "external:6379" if "redis" in args and failure == "port" else "127.0.0.1:3100"
            return subprocess.CompletedProcess(args, int(failure == "up" and "up" in args), address, "")

        with patch("subprocess.run", side_effect=command) as calls:
            with self.assertRaises(error) as caught:
                run_profile(Path("stack"), reports=reports)
            if failure == "timeout":
                self.assertIsNone(caught.exception.stdout)
                self.assertIsNone(caught.exception.stderr)
            projects = set()
            for call in calls.call_args_list:
                self.assertGreater(call.kwargs["timeout"], 0)
                args = call.args[0]
                if args[0] == "docker":
                    self.assertIn("compose.redis-reports.yaml" if reports else "compose.redis.yaml", args)
                    projects.add(args[args.index("-p") + 1])
            self.assertEqual(len(projects), 1)
            self.assertRegex(projects.pop(), r"^stepport-redis-[a-f0-9]{32}$")
            self.assertEqual(calls.call_args.args[0][-4:], ["down", "--volumes", "--rmi", "local"])
