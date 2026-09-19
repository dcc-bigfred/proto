package withrottle

import (
	"bufio"
	"errors"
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
	return []string{mAck(cmd)}
}

func mAck(cmd MCommand) string {
	return "M" + string(cmd.ThrottleID) + "+" + cmd.LocoKey + propSep
}

func mStealPrompt(cmd MCommand) string {
	return "M" + string(cmd.ThrottleID) + "S" + cmd.LocoKey + propSep + cmd.LocoKey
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
	waitHas(t, rec, "M0A*<;>f11")
	waitHas(t, rec, "M0A*<;>f01")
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
	waitHas(t, rec, "M0A*<;>F11")
	waitHas(t, rec, "M0A*<;>F01")
	if err := c.SendFn(9728, 1, true); err != nil {
		t.Fatal(err)
	}
	if n := rec.count("M0A*<;>F11"); n != 1 {
		t.Fatalf("F11 count = %d, want 1 (no pair when already on)", n)
	}
}

func TestSendFnPressReleaseF10UsesWildcardKey(t *testing.T) {
	host, port, rec := startScripted(t, acquireDump)
	c, err := NewClient(host, port, WithDeviceID("fn-f10"), WithName("fn-f10"), WithFunctionPressRelease())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.CleanUp() })

	if err := c.SendFn(9728, 5, true); err != nil {
		t.Fatal(err)
	}
	waitHas(t, rec, "M0A*<;>F15")
	waitHas(t, rec, "M0A*<;>F05")

	if err := c.SendFn(9728, 10, true); err != nil {
		t.Fatal(err)
	}
	waitHas(t, rec, "M0A*<;>F110")
	waitHas(t, rec, "M0A*<;>F010")
	for _, l := range rec.snapshot() {
		if strings.Contains(l, "M0AL9728<;>F") {
			t.Fatalf("function action must use *, got %v", rec.snapshot())
		}
	}

	if err := c.SendFn(9728, 10, false); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if rec.count("M0A*<;>F110") == 2 {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("F110 count = %d, want 2 (on then off); lines=%v", rec.count("M0A*<;>F110"), rec.snapshot())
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
				return []string{mStealPrompt(cmd)}
			}
			return []string{mAck(cmd)}
		case MOpSteal:
			return []string{mAck(cmd)}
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
	waitHas(t, rec, "M1AS3<;>V20")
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
					mStealPrompt(cmd),
					mStealPrompt(cmd),
				}
			}
			return []string{mAck(cmd)}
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

func TestEnsureAcceptsSlowAcquireDump(t *testing.T) {
	reply := func(line string) []string {
		cmd, ok := ParseM(line)
		if !ok || cmd.Op != MOpAdd {
			return nil
		}
		time.Sleep(2500 * time.Millisecond)
		return []string{mAck(cmd)}
	}
	host, port, _ := startScripted(t, reply)
	c, err := NewClient(host, port, WithDeviceID("slow-acq"), WithName("slow-acq"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.CleanUp() })
	start := time.Now()
	if err := c.SetSpeed(9728, 10, true, 128); err != nil {
		t.Fatal(err)
	}
	if d := time.Since(start); d < 2*time.Second {
		t.Fatalf("waited %v, want at least 2s for delayed dump", d)
	}
}

func TestEnsureMaxLocosFailsFast(t *testing.T) {
	reply := func(line string) []string {
		cmd, ok := ParseM(line)
		if !ok || cmd.Op != MOpAdd {
			return nil
		}
		return []string{"HMMax locos (10) exceeded, 9728 not added!"}
	}
	host, port, _ := startScripted(t, reply)
	c, err := NewClient(host, port, WithDeviceID("max-locos"), WithName("max-locos"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.CleanUp() })
	start := time.Now()
	err = c.SendFn(9728, 0, true)
	if !errors.Is(err, ErrLocoLimit) {
		t.Fatalf("SendFn = %v, want ErrLocoLimit", err)
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Fatalf("waited %v, want HM fail without acquireTimeout", d)
	}
}

func TestCleanUpReleasesAcquiredLocos(t *testing.T) {
	host, port, rec := startScripted(t, acquireDump)
	c, err := NewClient(host, port, WithDeviceID("rel"), WithName("rel"))
	if err != nil {
		t.Fatal(err)
	}
	if err := c.SetSpeed(9728, 10, true, 128); err != nil {
		t.Fatal(err)
	}
	waitHas(t, rec, "M0+L9728<;>L9728")
	if err := c.CleanUp(); err != nil {
		t.Fatal(err)
	}
	waitHas(t, rec, "M0-L9728<;>r")
	waitHas(t, rec, "Q")
}

func TestSetSpeedKeepsSpecificLocoKey(t *testing.T) {
	host, port, rec := startScripted(t, acquireDump)
	c, err := NewClient(host, port, WithDeviceID("spd-key"), WithName("spd-key"), WithFunctionPressRelease())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.CleanUp() })
	if err := c.SetSpeed(9728, 30, true, 128); err != nil {
		t.Fatal(err)
	}
	if err := c.EmergencyStop(9728, true); err != nil {
		t.Fatal(err)
	}
	if err := c.SendFn(9728, 10, true); err != nil {
		t.Fatal(err)
	}
	waitHas(t, rec, "M0AL9728<;>V30")
	waitHas(t, rec, "M0AL9728<;>X")
	waitHas(t, rec, "M0A*<;>F110")
	for _, l := range rec.snapshot() {
		if strings.Contains(l, "M0A*<;>V") || strings.Contains(l, "M0A*<;>X") {
			t.Fatalf("speed/estop must not use *: %v", rec.snapshot())
		}
		if strings.Contains(l, "M0AL9728<;>F") {
			t.Fatalf("function must not use L-key: %v", rec.snapshot())
		}
	}
}

func TestSendFnForceF10UsesWildcard(t *testing.T) {
	host, port, rec := startScripted(t, acquireDump)
	c, err := NewClient(host, port, WithDeviceID("fn-force10"), WithName("fn-force10"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.CleanUp() })
	if err := c.SendFn(9728, 10, true); err != nil {
		t.Fatal(err)
	}
	if err := c.SendFn(9728, 28, false); err != nil {
		t.Fatal(err)
	}
	waitHas(t, rec, "M0A*<;>f110")
	waitHas(t, rec, "M0A*<;>f028")
}

func TestSendFnPressReleaseF11AndF28(t *testing.T) {
	host, port, rec := startScripted(t, acquireDump)
	c, err := NewClient(host, port, WithDeviceID("fn-hi"), WithName("fn-hi"), WithFunctionPressRelease())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.CleanUp() })
	if err := c.SendFn(9728, 11, true); err != nil {
		t.Fatal(err)
	}
	if err := c.SendFn(9728, 28, true); err != nil {
		t.Fatal(err)
	}
	waitHas(t, rec, "M0A*<;>F111")
	waitHas(t, rec, "M0A*<;>F011")
	waitHas(t, rec, "M0A*<;>F128")
	waitHas(t, rec, "M0A*<;>F028")
}

func TestEnsureMaxLocosThenOtherAddrWorks(t *testing.T) {
	reply := func(line string) []string {
		cmd, ok := ParseM(line)
		if !ok || cmd.Op != MOpAdd {
			return nil
		}
		if cmd.LocoKey == "L9728" {
			return []string{"HMMax locos (10) exceeded, 9728 not added!"}
		}
		return []string{mAck(cmd)}
	}
	host, port, rec := startScripted(t, reply)
	c, err := NewClient(host, port, WithDeviceID("max-then"), WithName("max-then"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.CleanUp() })
	if err := c.SendFn(9728, 0, true); !errors.Is(err, ErrLocoLimit) {
		t.Fatalf("9728 = %v, want ErrLocoLimit", err)
	}
	if err := c.SetSpeed(3, 20, true, 128); err != nil {
		t.Fatal(err)
	}
	waitHas(t, rec, "M0AS3<;>V20")
}

func TestHMStealAlertDoesNotFailAcquire(t *testing.T) {
	reply := func(line string) []string {
		cmd, ok := ParseM(line)
		if !ok {
			return nil
		}
		if cmd.Op == MOpAdd {
			return []string{
				"HMAlready in use, Steal?",
				mAck(cmd),
			}
		}
		return nil
	}
	host, port, _ := startScripted(t, reply)
	c, err := NewClient(host, port, WithDeviceID("hm-steal"), WithName("hm-steal"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.CleanUp() })
	if err := c.SetSpeed(9728, 10, true, 128); err != nil {
		t.Fatal(err)
	}
}

func TestCleanUpReleasesMultipleLocos(t *testing.T) {
	host, port, rec := startScripted(t, acquireDump)
	c, err := NewClient(host, port, WithDeviceID("rel2"), WithName("rel2"))
	if err != nil {
		t.Fatal(err)
	}
	if err := c.SetSpeed(9728, 10, true, 128); err != nil {
		t.Fatal(err)
	}
	if err := c.SetSpeed(3, 5, true, 128); err != nil {
		t.Fatal(err)
	}
	if err := c.CleanUp(); err != nil {
		t.Fatal(err)
	}
	waitHas(t, rec, "M0-L9728<;>r")
	waitHas(t, rec, "M1-S3<;>r")
	waitHas(t, rec, "Q")
}

func TestParseMaxLocosAddr(t *testing.T) {
	addr, ok := parseMaxLocosAddr("Max locos (10) exceeded, 9728 not added!")
	if !ok || addr != 9728 {
		t.Fatalf("got %d ok=%v", addr, ok)
	}
	if _, ok := parseMaxLocosAddr("Max locos (10) exceeded"); ok {
		t.Fatal("missing address must fail")
	}
	if _, ok := parseMaxLocosAddr("something else"); ok {
		t.Fatal("unrelated HM must fail")
	}
}

func TestSecondLocoGetsOwnThrottleID(t *testing.T) {
	host, port, rec := startScripted(t, acquireDump)
	c, err := NewClient(host, port, WithDeviceID("two-id"), WithName("two-id"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.CleanUp() })
	if err := c.SetSpeed(9728, 10, true, 128); err != nil {
		t.Fatal(err)
	}
	if err := c.SetSpeed(9725, 20, true, 128); err != nil {
		t.Fatal(err)
	}
	waitHas(t, rec, "M0+L9728<;>L9728")
	waitHas(t, rec, "M1+L9725<;>L9725")
}

func TestSendFnDoesNotLeakBetweenLocos(t *testing.T) {
	host, port, rec := startScripted(t, acquireDump)
	c, err := NewClient(host, port, WithDeviceID("fn-leak"), WithName("fn-leak"), WithFunctionPressRelease())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.CleanUp() })
	if err := c.SendFn(9728, 10, true); err != nil {
		t.Fatal(err)
	}
	if err := c.SendFn(9725, 10, true); err != nil {
		t.Fatal(err)
	}
	waitHas(t, rec, "M0A*<;>F110")
	waitHas(t, rec, "M1A*<;>F110")
	if n := rec.count("M0A*<;>F110"); n != 1 {
		t.Fatalf("M0 F110 count = %d, want 1 (must not leak to first throttle)", n)
	}
	for _, l := range rec.snapshot() {
		if strings.Contains(l, "M0AL9725") || strings.Contains(l, "M1AL9728") {
			t.Fatalf("function used the other loco's key: %v", rec.snapshot())
		}
	}
}

func TestThrottleIDExhaustionReturnsLocoLimit(t *testing.T) {
	host, port, rec := startScripted(t, acquireDump)
	c, err := NewClient(host, port, WithDeviceID("id-full"), WithName("id-full"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.CleanUp() })
	for addr := uint16(3); addr <= 12; addr++ {
		if err := c.SetSpeed(addr, 5, true, 128); err != nil {
			t.Fatalf("SetSpeed(%d): %v", addr, err)
		}
	}
	if err := c.SetSpeed(13, 5, true, 128); !errors.Is(err, ErrLocoLimit) {
		t.Fatalf("11th loco = %v, want ErrLocoLimit", err)
	}
	for _, l := range rec.snapshot() {
		if l == "M0+S13<;>S13" || strings.HasSuffix(l, "+S13<;>S13") {
			t.Fatalf("11th loco must not send M+: %v", rec.snapshot())
		}
	}
}

func TestReleaseFreesThrottleID(t *testing.T) {
	host, port, rec := startScripted(t, acquireDump)
	c, err := NewClient(host, port, WithDeviceID("id-free"), WithName("id-free"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.CleanUp() })
	if err := c.SetSpeed(9728, 10, true, 128); err != nil {
		t.Fatal(err)
	}
	if err := c.SetSpeed(9725, 10, true, 128); err != nil {
		t.Fatal(err)
	}
	waitHas(t, rec, "M1+L9725<;>L9725")
	c.apply("M1-L9725<;>")
	if err := c.SetSpeed(3, 5, true, 128); err != nil {
		t.Fatal(err)
	}
	waitHas(t, rec, "M1+S3<;>S3")
}

func TestWildcardEchoUpdatesOwningLoco(t *testing.T) {
	host, port, _ := startScripted(t, acquireDump)
	c, err := NewClient(host, port, WithDeviceID("fn-echo-star"), WithName("fn-echo-star"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.CleanUp() })
	if err := c.SetSpeed(9728, 10, true, 128); err != nil {
		t.Fatal(err)
	}
	if err := c.SetSpeed(9725, 10, true, 128); err != nil {
		t.Fatal(err)
	}
	c.apply("M1A*<;>F110")
	fns25, err := c.ListFunctions(9725)
	if err != nil {
		t.Fatal(err)
	}
	if len(fns25) != 1 || fns25[0] != 10 {
		t.Fatalf("9725 functions = %v, want [10]", fns25)
	}
	fns28, err := c.ListFunctions(9728)
	if err != nil {
		t.Fatal(err)
	}
	if len(fns28) != 0 {
		t.Fatalf("9728 functions = %v, want empty", fns28)
	}
}

func TestSpeedAndEStopUsePerThrottleID(t *testing.T) {
	host, port, rec := startScripted(t, acquireDump)
	c, err := NewClient(host, port, WithDeviceID("spd-id"), WithName("spd-id"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.CleanUp() })
	if err := c.SetSpeed(9728, 10, true, 128); err != nil {
		t.Fatal(err)
	}
	if err := c.SetSpeed(9725, 40, true, 128); err != nil {
		t.Fatal(err)
	}
	if err := c.EmergencyStop(9725, true); err != nil {
		t.Fatal(err)
	}
	waitHas(t, rec, "M1AL9725<;>V40")
	waitHas(t, rec, "M1AL9725<;>X")
	waitHas(t, rec, "M0AL9728<;>V10")
}

func TestStealSecondLocoUsesOwnThrottleID(t *testing.T) {
	reply := func(line string) []string {
		cmd, ok := ParseM(line)
		if !ok {
			return nil
		}
		switch cmd.Op {
		case MOpAdd:
			if cmd.LocoKey == "L9725" {
				return []string{mStealPrompt(cmd)}
			}
			return []string{mAck(cmd)}
		case MOpSteal:
			return []string{mAck(cmd)}
		}
		return nil
	}
	host, port, rec := startScripted(t, reply)
	c, err := NewClient(host, port, WithDeviceID("steal-m1"), WithName("steal-m1"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.CleanUp() })
	if err := c.SetSpeed(9728, 10, true, 128); err != nil {
		t.Fatal(err)
	}
	if err := c.SetSpeed(9725, 20, true, 128); err != nil {
		t.Fatal(err)
	}
	waitHas(t, rec, "M1SL9725<;>L9725")
	if rec.count("M0SL9725<;>L9725") != 0 {
		t.Fatalf("steal for 9725 used throttle 0: %v", rec.snapshot())
	}
}

func TestSendFnForceDoesNotLeakBetweenLocos(t *testing.T) {
	host, port, rec := startScripted(t, acquireDump)
	c, err := NewClient(host, port, WithDeviceID("fn-force-leak"), WithName("fn-force-leak"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.CleanUp() })
	if err := c.SendFn(9728, 10, true); err != nil {
		t.Fatal(err)
	}
	if err := c.SendFn(9725, 10, true); err != nil {
		t.Fatal(err)
	}
	waitHas(t, rec, "M0A*<;>f110")
	waitHas(t, rec, "M1A*<;>f110")
	if n := rec.count("M0A*<;>f110"); n != 1 {
		t.Fatalf("M0 f110 count = %d, want 1", n)
	}
}

func TestUnknownWildcardEchoIsIgnored(t *testing.T) {
	host, port, _ := startScripted(t, acquireDump)
	c, err := NewClient(host, port, WithDeviceID("fn-unk-star"), WithName("fn-unk-star"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.CleanUp() })
	if err := c.SetSpeed(9728, 10, true, 128); err != nil {
		t.Fatal(err)
	}
	if err := c.SetSpeed(9725, 10, true, 128); err != nil {
		t.Fatal(err)
	}
	c.apply("M5A*<;>F110")
	for _, addr := range []uint16{9728, 9725} {
		fns, err := c.ListFunctions(addr)
		if err != nil {
			t.Fatal(err)
		}
		if len(fns) != 0 {
			t.Fatalf("%d functions = %v, want empty after unknown throttle echo", addr, fns)
		}
	}
}

func TestRemoveWildcardFreesThrottleID(t *testing.T) {
	host, port, rec := startScripted(t, acquireDump)
	c, err := NewClient(host, port, WithDeviceID("rel-star"), WithName("rel-star"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.CleanUp() })
	if err := c.SetSpeed(9728, 10, true, 128); err != nil {
		t.Fatal(err)
	}
	if err := c.SetSpeed(9725, 10, true, 128); err != nil {
		t.Fatal(err)
	}
	c.apply("M1-*<;>")
	if err := c.SetSpeed(3, 5, true, 128); err != nil {
		t.Fatal(err)
	}
	waitHas(t, rec, "M1+S3<;>S3")
}

func TestAcquireTimeoutFreesThrottleID(t *testing.T) {
	reply := func(line string) []string {
		cmd, ok := ParseM(line)
		if !ok || cmd.Op != MOpAdd {
			return nil
		}
		if cmd.LocoKey == "L9725" {
			return nil
		}
		return []string{mAck(cmd)}
	}
	host, port, rec := startScripted(t, reply)
	c, err := NewClient(host, port, WithDeviceID("acq-to"), WithName("acq-to"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.CleanUp() })
	if err := c.SetSpeed(9728, 10, true, 128); err != nil {
		t.Fatal(err)
	}
	if err := c.SetSpeed(9725, 10, true, 128); !errors.Is(err, ErrAcquireTimeout) {
		t.Fatalf("9725 = %v, want ErrAcquireTimeout", err)
	}
	if err := c.SetSpeed(3, 5, true, 128); err != nil {
		t.Fatal(err)
	}
	waitHas(t, rec, "M1+S3<;>S3")
}
