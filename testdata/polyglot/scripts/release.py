"""Builds a release."""
import sys


def tag(version):
    # A version starts with a v.
    if version.startswith("v"):
        return version
    return "v" + version


if __name__ == "__main__":
    print(tag(sys.argv[1]))
