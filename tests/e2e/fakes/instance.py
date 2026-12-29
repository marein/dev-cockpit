# Shared by the fakes that count the servers they left running.
import os


def same_instance(pid):
    """Whether a process has this instance's HOME. Another instance can run the
    same fakes at the same time."""
    with open("/proc/%s/environ" % pid, "rb") as f:
        return b"HOME=" + os.fsencode(os.environ.get("HOME", "")) in f.read().split(b"\0")
