"""Rehearse the manual S3 request limits in memory. No AWS transport or inputs."""

from collections import Counter
import sys
import time


# Fixed examples only. Never enumerate a bucket or infer ownership from a prefix.
PREFIX = "runs/" + "a" * 32 + "/"
PROBE = PREFIX + "control.json"
REPORTS = tuple(PREFIX + "reports/" + report + ".json" for report in (
    "ABCDEFGHIJKLMNOPQRSTUVWXYZ", "BCDEFGHIJKLMNOPQRSTUVWXYZ2", "CDEFGHIJKLMNOPQRSTUVWXYZ23",
))
KEYS = frozenset((PROBE, *REPORTS))
SENTINEL = "protected/sentinel"
BODY_LIMIT = 64 << 10
ACTIVE = Counter(STS=5, GET=9, PUT=5)
CLEANUP = Counter(GET=9, DELETE=4)


class Budget:
    def __init__(self, *, cleanup=False, clock=time.monotonic):
        self.clock = clock
        self.deadline = clock() + (30 if cleanup else 60)
        self.remaining = (CLEANUP if cleanup else ACTIVE).copy()

    def reserve(self, operation, *, request_bytes=0, response_bytes=0):
        # Each attempt consumes one slot even if it uses less than 64 KiB per direction.
        if not (0 <= request_bytes <= BODY_LIMIT and 0 <= response_bytes <= BODY_LIMIT):
            raise ValueError("body limit exceeded")
        if self.clock() >= self.deadline or self.remaining[operation] <= 0:
            raise ValueError("request limit or deadline reached")
        self.remaining[operation] -= 1


def cleanup(objects, confirmed, budget):
    """Only remove exact, confirmed creations with unchanged evidence."""
    if not confirmed.keys() <= KEYS:
        raise ValueError("unexpected cleanup key")
    for key, original in confirmed.items():
        budget.reserve("GET", response_bytes=len(objects.get(key, b"")))
        if objects.get(key) != original:
            raise ValueError("object changed or missing")
        budget.reserve("DELETE")
        del objects[key]
        budget.reserve("GET")
        if key in objects:
            raise ValueError("cleanup unconfirmed")
    budget.reserve("GET", response_bytes=len(objects.get(SENTINEL, b"")))
    if objects.get(SENTINEL) != b"foreign":
        raise ValueError("foreign sentinel changed")


def rehearse():
    active = Budget()
    objects = {SENTINEL: b"foreign"}
    confirmed = {}
    try:
        for _ in range(5):
            active.reserve("STS")
        active.reserve("GET")  # Foreign sentinel before the run.
        active.reserve("GET")  # Missing probe with list permission.
        active.reserve("GET")  # Missing probe without list permission.
        for key, body in zip((PROBE, *REPORTS), (b"first", b"empty", b"held", b"next"), strict=True):
            if key == REPORTS[1]:
                active.reserve("GET")  # Held before release.
            active.reserve("PUT", request_bytes=len(body))
            objects[key] = confirmed[key] = body
            if key == PROBE:
                active.reserve("PUT")  # Rejected conditional replacement.
            active.reserve("GET", response_bytes=len(body))
        active.reserve("GET")  # Denied read of a known report.
    finally:
        reserved = Budget(cleanup=True)
        cleanup(objects, confirmed, reserved)
    if +active.remaining or +reserved.remaining or objects != {SENTINEL: b"foreign"}:
        raise ValueError("incomplete rehearsal")


def main(args):
    if not args:
        print("Disabled. No AWS calls.")
        return 0
    if args != ["--rehearse"]:
        print("Usage: check_s3_plan.py [--rehearse]", file=sys.stderr)
        return 2
    try:
        rehearse()
    except ValueError:
        print("Rehearsal stopped. Check the request limits and cleanup evidence.", file=sys.stderr)
        return 1
    calls = ACTIVE + CLEANUP
    limits = ", ".join(f"{calls[op]} {op}" for op in ("STS", "PUT", "GET", "DELETE"))
    print(f"Offline rehearsal only. {limits}. Body budget of {calls.total() * 2 * BODY_LIMIT} bytes. "
          "Live AWS evidence pending.")
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
