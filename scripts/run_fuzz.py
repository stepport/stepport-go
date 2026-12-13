"""Exercise each Go fuzz target separately with a short CI budget."""

import subprocess


def lines(*args):
    return subprocess.check_output(["go", *args], text=True).splitlines()


def main():
    count = 0
    for package in lines("list", "./..."):
        for name in lines("test", "-list=^Fuzz", package):
            if not name.startswith("Fuzz"):
                continue
            print(f"Fuzzing {package}.{name}", flush=True)
            subprocess.run([
                "go", "test", "-run=^$", f"-fuzz=^{name}$", "-parallel=1",
                "-fuzztime=5s", "-fuzzminimizetime=100ms", package,
            ], check=True)
            count += 1
    if not count:
        raise SystemExit("No fuzz targets found")
    print(f"Checked {count} fuzz targets.")


if __name__ == "__main__":
    main()
