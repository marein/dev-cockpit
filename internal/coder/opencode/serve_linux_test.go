package opencode

import (
	"bufio"
	"fmt"
	"net"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// TestServeStarter is not a test of its own: run as a child of the test
// below, it boots a server that dies with it and prints its pid and port.
func TestServeStarter(t *testing.T) {
	if os.Getenv("OPENCODE_SERVE_STARTER") == "" {
		t.Skip("only runs as the starter of TestTheServerDiesWithItsStarter")
	}
	s, err := startServe(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	pid := 0
	for _, server := range serversUnder(os.Getpid()) {
		pid = server
	}
	fmt.Println(pid, strings.TrimPrefix(s.base, "http://127.0.0.1:"))
	time.Sleep(time.Minute)
}

// A starter that ends without its deferred stop, a helper killed outright or
// a cockpit restarting while it clears what a compaction left, leaves no
// server and no open port behind. The real opencode serves where one is
// installed, the test binary stands in elsewhere.
func TestTheServerDiesWithItsStarter(t *testing.T) {
	if _, err := exec.LookPath("opencode"); err != nil {
		standInOpencode(t)
	}
	for _, end := range []syscall.Signal{syscall.SIGKILL, syscall.SIGTERM} {
		t.Run(end.String(), func(t *testing.T) {
			starter := exec.Command(os.Args[0], "-test.run=^TestServeStarter$")
			starter.Env = append(os.Environ(), "OPENCODE_SERVE_STARTER=1")
			out, err := starter.StdoutPipe()
			if err != nil {
				t.Fatal(err)
			}
			if err := starter.Start(); err != nil {
				t.Fatal(err)
			}
			defer func() { _ = starter.Process.Kill(); _ = starter.Wait() }()
			line, _ := bufio.NewReader(out).ReadString('\n')
			var pid int
			var port string
			if _, err := fmt.Sscan(line, &pid, &port); err != nil || pid == 0 {
				t.Fatalf("the starter printed %q", line)
			}
			if !listening(port) || !serving(pid) {
				t.Fatal("no server runs on the port")
			}
			_ = starter.Process.Signal(end)
			_ = starter.Wait()
			deadline := time.Now().Add(5 * time.Second)
			for listening(port) || serving(pid) {
				if time.Now().After(deadline) {
					_ = syscall.Kill(pid, syscall.SIGKILL)
					t.Fatalf("the server on %s outlived its starter", port)
				}
				time.Sleep(20 * time.Millisecond)
			}
		})
	}
}

func listening(port string) bool {
	conn, err := net.DialTimeout("tcp", "127.0.0.1:"+port, time.Second)
	if err == nil {
		conn.Close()
	}
	return err == nil
}

// serversUnder are the living servers a process started.
func serversUnder(parent int) []int {
	entries, _ := os.ReadDir("/proc")
	var pids []int
	for _, e := range entries {
		pid, err := strconv.Atoi(e.Name())
		if err != nil || !serving(pid) {
			continue
		}
		if fields := procStat(pid); len(fields) > 1 && fields[1] == strconv.Itoa(parent) {
			pids = append(pids, pid)
		}
	}
	return pids
}

// serving is whether the process is a server and lives.
func serving(pid int) bool {
	argv, _ := os.ReadFile(fmt.Sprintf("/proc/%d/cmdline", pid))
	fields := procStat(pid)
	return len(fields) > 0 && fields[0] != "Z" && strings.Contains(string(argv), "serve\x00--stdio\x00")
}

// procStat are the fields of a process behind its name: state, parent.
func procStat(pid int) []string {
	stat, _ := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	return strings.Fields(string(stat[strings.LastIndexByte(string(stat), ')')+1:]))
}
