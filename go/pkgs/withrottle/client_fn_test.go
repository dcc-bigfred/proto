package withrottle

import (
	"bufio"
	"net"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

type lineRec struct {
	mu    sync.Mutex
	lines []string
}

func (r *lineRec) add(line string) {
	r.mu.Lock()
	r.lines = append(r.lines, line)
	r.mu.Unlock()
}

func (r *lineRec) snapshot() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.lines...)
}

func (r *lineRec) has(sub string) bool {
	for _, l := range r.snapshot() {
		if l == sub {
			return true
		}
	}
	return false
}

func (r *lineRec) count(sub string) int {
	n := 0
	for _, l := range r.snapshot() {
		if l == sub {
			n++
		}
	}
	return n
}

func startScripted(t *testing.T, reply func(line string) []string) (string, uint16, *lineRec) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	rec := &lineRec{}
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		for _, line := range []string{"VN2.0", "HTtest", "*10", "PPA1"} {
			_, _ = conn.Write([]byte(line + "\n"))
		}
		sc := bufio.NewScanner(conn)
		for sc.Scan() {
			line := strings.TrimRight(sc.Text(), "\r")
			rec.add(line)
			for _, out := range reply(line) {
				_, _ = conn.Write([]byte(out + "\n"))
			}
		}
	}()
	tcp := ln.Addr().(*net.TCPAddr)
	return "127.0.0.1", uint16(tcp.Port), rec
}

func acquireDump(line string) []string {
	cmd, ok := ParseM(line)
	if !ok || cmd.Op != MOpAdd {
		return nil
	}
	return []string{"M0+" + cmd.LocoKey + propSep}
}

func waitHas(t *testing.T, rec *lineRec, sub string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if rec.has(sub) {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("missing %q in %v", sub, rec.snapshot())
}

func TestSendFnForceAbsoluteOnOff(t *testing.T) {
	host, port, rec := startScripted(t, acquireDump)
	c, err := NewClient(host, port, WithDeviceID("fn-force"), WithName("fn-force"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.CleanUp() })

	if err := c.SendFn(9728, 1, true); err != nil {
		t.Fatal(err)
	}
	if err := c.SendFn(9728, 1, false); err != nil {
		t.Fatal(err)
	}
	waitHas(t, rec, "M0AL9728<;>f11")
	waitHas(t, rec, "M0AL9728<;>f01")
}

func TestSendFnPressReleasePairAndSkipUnchanged(t *testing.T) {
	host, port, rec := startScripted(t, acquireDump)
	c, err := NewClient(host, port, WithDeviceID("fn-pr"), WithName("fn-pr"), WithFunctionPressRelease())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.CleanUp() })

	if err := c.SendFn(9728, 1, true); err != nil {
		t.Fatal(err)
	}
	waitHas(t, rec, "M0AL9728<;>F11")
	waitHas(t, rec, "M0AL9728<;>F01")
	if err := c.SendFn(9728, 1, true); err != nil {
		t.Fatal(err)
	}
	if n := rec.count("M0AL9728<;>F11"); n != 1 {
		t.Fatalf("F11 count = %d, want 1 (no pair when already on)", n)
	}
}

func TestSendFnPressReleaseEchoDoesNotFlipCache(t *testing.T) {
	reply := func(line string) []string {
		out := acquireDump(line)
		cmd, ok := ParseM(line)
		if ok && cmd.Op == MOpAction && len(cmd.Properties) > 0 && cmd.Properties[0] == "F01" {
			out = append(out, "M0AL9728<;>F01")
		}
		return out
	}
	host, port, _ := startScripted(t, reply)
	c, err := NewClient(host, port, WithDeviceID("fn-echo"), WithName("fn-echo"), WithFunctionPressRelease())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.CleanUp() })

	if err := c.SendFn(9728, 1, true); err != nil {
		t.Fatal(err)
	}
	time.Sleep(50 * time.Millisecond)
	fns, err := c.ListFunctions(9728)
	if err != nil {
		t.Fatal(err)
	}
	if len(fns) != 1 || fns[0] != 1 {
		t.Fatalf("ListFunctions = %v, want [1] after echo F01", fns)
	}
}

func TestSendFnOutOfRange(t *testing.T) {
	host, port, rec := startScripted(t, acquireDump)
	c, err := NewClient(host, port, WithDeviceID("fn-range"), WithName("fn-range"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.CleanUp() })
	if err := c.SendFn(3, 32, true); err == nil {
		t.Fatal("expected out of range")
	}
	for _, l := range rec.snapshot() {
		if strings.HasPrefix(l, "M0+") {
			t.Fatalf("invalid fn acquired a loco: %v", rec.snapshot())
		}
	}
}

func TestStealAnswersOnceAndDoesNotLatchSession(t *testing.T) {
	var mu sync.Mutex
	stolen := map[string]int{}
	reply := func(line string) []string {
		cmd, ok := ParseM(line)
		if !ok {
			return nil
		}
		switch cmd.Op {
		case MOpAdd:
			mu.Lock()
			n := stolen[cmd.LocoKey]
			stolen[cmd.LocoKey]++
			mu.Unlock()
			if cmd.LocoKey == "L9728" && n == 0 {
				return []string{"M0S" + cmd.LocoKey + propSep + cmd.LocoKey}
			}
			return []string{"M0+" + cmd.LocoKey + propSep}
		case MOpSteal:
			return []string{"M0+" + cmd.LocoKey + propSep}
		}
		return nil
	}
	host, port, rec := startScripted(t, reply)
	c, err := NewClient(host, port, WithDeviceID("steal"), WithName("steal"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.CleanUp() })

	if err := c.SetSpeed(9728, 10, true, 128); err != nil {
		t.Fatal(err)
	}
	waitHas(t, rec, "M0SL9728<;>L9728")
	if n := rec.count("M0SL9728<;>L9728"); n != 1 {
		t.Fatalf("steal answers = %d, want 1", n)
	}
	if err := c.SetSpeed(3, 20, true, 128); err != nil {
		t.Fatal(err)
	}
	waitHas(t, rec, "M0AS3<;>V20")
}

func TestStealRepeatedPromptRefusesThenOtherAddrWorks(t *testing.T) {
	reply := func(line string) []string {
		cmd, ok := ParseM(line)
		if !ok {
			return nil
		}
		switch cmd.Op {
		case MOpAdd:
			if cmd.LocoKey == "L9728" {
				return []string{
					"M0S" + cmd.LocoKey + propSep + cmd.LocoKey,
					"M0S" + cmd.LocoKey + propSep + cmd.LocoKey,
				}
			}
			return []string{"M0+" + cmd.LocoKey + propSep}
		}
		return nil
	}
	host, port, rec := startScripted(t, reply)
	c, err := NewClient(host, port, WithDeviceID("steal2"), WithName("steal2"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.CleanUp() })

	if err := c.SendFn(9728, 0, true); err != ErrStealRefused {
		t.Fatalf("SendFn steal = %v, want ErrStealRefused", err)
	}
	waitHas(t, rec, "M0SL9728<;>L9728")
	if err := c.SetSpeed(3, 5, true, 128); err != nil {
		t.Fatal(err)
	}
}

func TestHeartbeatFractionalPeriod(t *testing.T) {
	c := &Client{}
	c.apply("*10.0")
	if c.hbPeriod != 10*time.Second {
		t.Fatalf("hbPeriod = %v, want 10s", c.hbPeriod)
	}
	c.apply("*2")
	if c.hbPeriod != 2*time.Second {
		t.Fatalf("hbPeriod = %v, want 2s", c.hbPeriod)
	}
}

func TestSetSpeed128StaysUnscaled(t *testing.T) {
	host, port, rec := startScripted(t, acquireDump)
	c, err := NewClient(host, port, WithDeviceID("spd128"), WithName("spd128"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.CleanUp() })
	if err := c.SetSpeed(3, 50, true, 128); err != nil {
		t.Fatal(err)
	}
	waitHas(t, rec, "M0AS3<;>V50")
	for _, l := range rec.snapshot() {
		if strings.Contains(l, "s1") || strings.Contains(l, "s2") || strings.Contains(l, "s8") {
			t.Fatalf("128-step SetSpeed must not send s: %v", rec.snapshot())
		}
	}
}

func TestSetSpeed28SendsModeAndScaledV(t *testing.T) {
	host, port, rec := startScripted(t, acquireDump)
	c, err := NewClient(host, port, WithDeviceID("spd28"), WithName("spd28"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.CleanUp() })
	if err := c.SetSpeed(3, 14, true, 28); err != nil {
		t.Fatal(err)
	}
	waitHas(t, rec, "M0AS3<;>s2")
	wantV := WireSpeedFromDCC(14, 28)
	waitHas(t, rec, "M0AS3<;>V"+strconv.Itoa(wantV))
	if err := c.SetSpeed(3, 20, true, 28); err != nil {
		t.Fatal(err)
	}
	if n := rec.count("M0AS3<;>s2"); n != 1 {
		t.Fatalf("s2 sent %d times, want once", n)
	}
}
