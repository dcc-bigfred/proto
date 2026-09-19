package withrottle

import (
	"bufio"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// ErrAcquireTimeout is returned when the server never acks M+ within acquireTimeout.
var ErrAcquireTimeout = errors.New("withrottle: acquire timeout")

// ErrLocoLimit is returned when the station rejects M+ with an HM "Max locos"
// alert, or when all 10 MultiThrottle instances ('0'–'9') are already assigned.
var ErrLocoLimit = errors.New("withrottle: command station loco limit exceeded")

// ErrUnsupported is returned for operations WiThrottle cannot express (CV programming).
var ErrUnsupported = errors.New("withrottle: operation not supported")

// ErrStealRefused is returned when a steal prompt is repeated after we already answered.
var ErrStealRefused = errors.New("withrottle: steal not supported")

// acquireTimeout is how long ensure waits for M+ (or HM Max locos / M…S).
// JMRI acks in milliseconds; RB1110 often bursts the whole acquire dump
// ~2.5s after M+, so 2s timed out on a live station and every later
// SendFn/SetSpeed failed with ErrAcquireTimeout.
const acquireTimeout = 5 * time.Second

// MultiThrottle instance letters assigned one-per-acquired-address so that
// SendFn's "*" key cannot broadcast across other locos on this TCP session.
const (
	throttleIDMin byte = '0'
	throttleIDMax byte = '9'
)

// fnEchoQuietFor is how long inbound F/f echoes are ignored after we send a
// press/release pair, so a latching F0n does not flip the local cache.
const fnEchoQuietFor = 500 * time.Millisecond

// Option configures NewClient.
type Option func(*clientOpts)

type clientOpts struct {
	deviceID     string
	name         string
	pressRelease bool
}

type fnEchoKey struct {
	addr uint16
	fn   uint8
}

// WithDeviceID sets the HU identity (default proto-<8 hex>).
func WithDeviceID(id string) Option {
	return func(o *clientOpts) { o.deviceID = id }
}

// WithName sets the N name (default "proto").
func WithName(name string) Option {
	return func(o *clientOpts) { o.name = name }
}

// WithFunctionPressRelease emits F1<n>/F0<n> pairs instead of f (force).
// Use this against stations that ignore the force form (RB1110).
func WithFunctionPressRelease() Option {
	return func(o *clientOpts) { o.pressRelease = true }
}

// Snapshot is lock-free client counters for telemetry.RegisterWithrottle.
type Snapshot struct {
	LinesTx         uint64
	LinesRx         uint64
	AcquireTimeouts uint64
	HeartbeatsSent  uint64
	LastRxUnixNano  int64
}

// MetricsSource is implemented by *Client.
type MetricsSource interface {
	Metrics() Snapshot
}

// Client is a WiThrottle TCP throttle (JMRI / DCC-EX / LNWI / RB1110).
// commandstation.NewWiThrottle wraps it as a Station.
type Client struct {
	conn net.Conn
	r    *bufio.Reader
	wmu  sync.Mutex

	mu           sync.Mutex
	acquired     map[uint16]struct{}
	pending      map[uint16]chan struct{}
	speed        map[uint16]uint8
	forward      map[uint16]bool
	fn           map[uint16]uint32
	stepMode     map[uint16]uint8
	stealSent    map[uint16]struct{}
	stealRefused map[uint16]struct{}
	fnEchoQuiet  map[fnEchoKey]time.Time
	acquireErr   map[uint16]error
	throttleID   map[uint16]byte
	byThrottle   map[byte]uint16
	pressRelease bool
	hbPeriod     time.Duration
	errCh        chan error
	closed       chan struct{}

	linesTx         atomic.Uint64
	linesRx         atomic.Uint64
	acquireTimeouts atomic.Uint64
	heartbeatsSent  atomic.Uint64
	lastRx          atomic.Int64
}

// Metrics returns a point-in-time counter snapshot.
func (c *Client) Metrics() Snapshot {
	return Snapshot{
		LinesTx:         c.linesTx.Load(),
		LinesRx:         c.linesRx.Load(),
		AcquireTimeouts: c.acquireTimeouts.Load(),
		HeartbeatsSent:  c.heartbeatsSent.Load(),
		LastRxUnixNano:  c.lastRx.Load(),
	}
}

// NewClient dials host:port and registers as a WiThrottle throttle.
func NewClient(host string, port uint16, opts ...Option) (*Client, error) {
	cfg := clientOpts{name: "proto"}
	for _, o := range opts {
		o(&cfg)
	}
	if cfg.deviceID == "" {
		var b [4]byte
		if _, err := rand.Read(b[:]); err != nil {
			return nil, err
		}
		cfg.deviceID = "proto-" + hex.EncodeToString(b[:])
	}
	addr := net.JoinHostPort(host, fmt.Sprintf("%d", port))
	conn, err := net.DialTimeout("tcp", addr, 5*time.Second)
	if err != nil {
		return nil, err
	}
	c := &Client{
		conn:         conn,
		r:            bufio.NewReaderSize(conn, maxLineBytes),
		acquired:     map[uint16]struct{}{},
		pending:      map[uint16]chan struct{}{},
		speed:        map[uint16]uint8{},
		forward:      map[uint16]bool{},
		fn:           map[uint16]uint32{},
		stepMode:     map[uint16]uint8{},
		stealSent:    map[uint16]struct{}{},
		stealRefused: map[uint16]struct{}{},
		fnEchoQuiet:  map[fnEchoKey]time.Time{},
		acquireErr:   map[uint16]error{},
		throttleID:   map[uint16]byte{},
		byThrottle:   map[byte]uint16{},
		pressRelease: cfg.pressRelease,
		errCh:        make(chan error, 1),
		closed:       make(chan struct{}),
		hbPeriod:     time.Duration(heartbeatSecs) * time.Second,
	}
	for _, line := range []string{"N" + cfg.name, "HU" + cfg.deviceID, "*+"} {
		if err := c.write(line); err != nil {
			_ = conn.Close()
			return nil, err
		}
	}
	if err := conn.SetReadDeadline(time.Now().Add(5 * time.Second)); err != nil {
		_ = conn.Close()
		return nil, err
	}
	sawVN := false
	for i := 0; i < 16; i++ {
		line, err := c.readLine()
		if err != nil {
			_ = conn.Close()
			return nil, fmt.Errorf("withrottle handshake: %w", err)
		}
		c.apply(line)
		if strings.HasPrefix(line, "VN") {
			sawVN = true
		}
		if strings.HasPrefix(line, "HT") {
			break
		}
	}
	if !sawVN {
		_ = conn.Close()
		return nil, fmt.Errorf("withrottle: no VN handshake")
	}
	_ = conn.SetReadDeadline(time.Time{})
	go c.readLoop()
	go c.heartbeatLoop()
	return c, nil
}

func (c *Client) write(line string) error {
	c.wmu.Lock()
	defer c.wmu.Unlock()
	_, err := c.conn.Write([]byte(line + "\n"))
	if err == nil {
		c.linesTx.Add(1)
	}
	return err
}

func (c *Client) readLine() (string, error) {
	line, err := c.r.ReadString('\n')
	if err != nil {
		return "", err
	}
	c.linesRx.Add(1)
	c.lastRx.Store(time.Now().UnixNano())
	return strings.TrimRight(line, "\r\n"), nil
}

func (c *Client) readLoop() {
	defer close(c.closed)
	for {
		line, err := c.readLine()
		if err != nil {
			select {
			case c.errCh <- err:
			default:
			}
			return
		}
		c.apply(line)
	}
}

func (c *Client) heartbeatLoop() {
	c.mu.Lock()
	d := c.hbPeriod / 2
	c.mu.Unlock()
	if d <= 0 {
		d = 5 * time.Second
	}
	t := time.NewTicker(d)
	defer t.Stop()
	for {
		select {
		case <-c.closed:
			return
		case <-t.C:
			if err := c.write("*"); err != nil {
				select {
				case c.errCh <- err:
				default:
				}
				_ = c.conn.Close()
				return
			}
			c.heartbeatsSent.Add(1)
		}
	}
}

func (c *Client) apply(line string) {
	if strings.HasPrefix(line, "*") && len(line) > 1 {
		c.applyHeartbeat(line[1:])
		return
	}
	if strings.HasPrefix(line, "HM") {
		// Alerts are not M-lines. Steal is handled on M…S; Max locos fails the
		// pending acquire so the caller is not stuck until acquireTimeout.
		c.applyHM(line[2:])
		return
	}
	cmd, ok := ParseM(line)
	if !ok {
		return
	}
	addr, ok := c.resolveAddr(cmd)
	if !ok {
		return
	}
	if cmd.Op == MOpSteal {
		c.applySteal(addr, cmd.LocoKey)
		return
	}
	if cmd.Op == MOpRemove {
		c.releaseThrottle(addr)
		return
	}
	if cmd.Op == MOpAdd || cmd.Op == MOpAction {
		c.noteAcquired(addr)
	}
	if cmd.Op != MOpAction || len(cmd.Properties) == 0 {
		return
	}
	prop := cmd.Properties[0]
	c.mu.Lock()
	defer c.mu.Unlock()
	switch {
	case len(prop) >= 2 && prop[0] == 'V':
		if speed, ok := parseSpeedValue(prop); ok {
			c.speed[addr] = speed
		}
	case len(prop) >= 2 && prop[0] == 'R':
		c.forward[addr] = prop[1] != '0'
	case len(prop) >= 2 && prop[0] == 'F':
		fn, on, ok := parsePress(prop)
		if !ok || c.fnEchoSuppressedLocked(addr, uint8(fn)) {
			return
		}
		c.setFnBits(addr, uint8(fn), on)
	case len(prop) >= 2 && prop[0] == 'f':
		fn, on, ok := parseForce(prop)
		if !ok || c.fnEchoSuppressedLocked(addr, uint8(fn)) {
			return
		}
		c.setFnBits(addr, uint8(fn), on)
	}
}

func (c *Client) applyHeartbeat(rest string) {
	if rest == "+" || rest == "-" {
		return
	}
	n, err := strconv.Atoi(rest)
	if err != nil {
		f, ferr := strconv.ParseFloat(rest, 64)
		if ferr != nil {
			return
		}
		n = int(f)
	}
	if n <= 0 {
		return
	}
	c.mu.Lock()
	c.hbPeriod = time.Duration(n) * time.Second
	c.mu.Unlock()
}

func (c *Client) applyHM(msg string) {
	if strings.Contains(msg, "Steal") {
		// Steal is confirmed on M…S, not HM. Do not latch the whole session.
		return
	}
	// RB1110: "HMMax locos (10) exceeded, 9728 not added!" — the loco table is
	// global across WiThrottle sessions. Without this, ensure waits 5s and
	// returns a generic timeout.
	if !strings.Contains(strings.ToLower(msg), "max locos") {
		return
	}
	addr, ok := parseMaxLocosAddr(msg)
	if !ok {
		return
	}
	c.failPending(addr, ErrLocoLimit)
}

func parseMaxLocosAddr(msg string) (uint16, bool) {
	const suffix = " not added!"
	i := strings.LastIndex(msg, ",")
	if i < 0 {
		return 0, false
	}
	rest := strings.TrimSpace(msg[i+1:])
	rest = strings.TrimSuffix(rest, suffix)
	n, err := strconv.ParseUint(strings.TrimSpace(rest), 10, 16)
	if err != nil || n == 0 {
		return 0, false
	}
	return uint16(n), true
}

func (c *Client) failPending(addr uint16, err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.acquireErr[addr] = err
	c.releaseThrottleLocked(addr)
	if ch, ok := c.pending[addr]; ok {
		c.signal(ch)
		delete(c.pending, addr)
	}
}

func (c *Client) applySteal(addr uint16, key string) {
	c.mu.Lock()
	if _, sent := c.stealSent[addr]; sent {
		c.stealRefused[addr] = struct{}{}
		c.releaseThrottleLocked(addr)
		if ch, ok := c.pending[addr]; ok {
			c.signal(ch)
			delete(c.pending, addr)
		}
		c.mu.Unlock()
		return
	}
	c.stealSent[addr] = struct{}{}
	id, ok := c.throttleID[addr]
	c.mu.Unlock()
	if !ok {
		return
	}
	_ = c.write(mLine(id, 'S', key, key))
}

func (c *Client) fnEchoSuppressedLocked(addr uint16, fn uint8) bool {
	until, ok := c.fnEchoQuiet[fnEchoKey{addr: addr, fn: fn}]
	return ok && time.Now().Before(until)
}

func (c *Client) setFnBits(addr uint16, fn uint8, on bool) {
	bits := c.fn[addr]
	if on {
		bits |= 1 << fn
	} else {
		bits &^= 1 << fn
	}
	c.fn[addr] = bits
}

func (c *Client) noteAcquired(addr uint16) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, ok := c.throttleID[addr]; !ok {
		return
	}
	c.acquired[addr] = struct{}{}
	if ch, ok := c.pending[addr]; ok {
		c.signal(ch)
		delete(c.pending, addr)
	}
}

func (c *Client) signal(ch chan struct{}) {
	select {
	case <-ch:
	default:
		close(ch)
	}
}

func mLine(id byte, op byte, key, payload string) string {
	return "M" + string(id) + string(op) + key + propSep + payload
}

func (c *Client) resolveAddr(cmd MCommand) (uint16, bool) {
	if addr, _, ok := ParseLocoKey(cmd.LocoKey); ok {
		return addr, true
	}
	if cmd.LocoKey != fnAllKey {
		return 0, false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	addr, ok := c.byThrottle[cmd.ThrottleID]
	return addr, ok
}

// throttleFor returns the MultiThrottle instance for addr, allocating the
// lowest free '0'–'9' when this address is new. ErrLocoLimit if the pool is full.
func (c *Client) throttleFor(addr uint16) (byte, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.allocThrottleLocked(addr)
}

func (c *Client) allocThrottleLocked(addr uint16) (byte, error) {
	if id, ok := c.throttleID[addr]; ok {
		return id, nil
	}
	for id := throttleIDMin; id <= throttleIDMax; id++ {
		if _, used := c.byThrottle[id]; !used {
			c.throttleID[addr] = id
			c.byThrottle[id] = addr
			return id, nil
		}
	}
	return 0, ErrLocoLimit
}

func (c *Client) releaseThrottle(addr uint16) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.releaseThrottleLocked(addr)
}

func (c *Client) releaseThrottleLocked(addr uint16) {
	if id, ok := c.throttleID[addr]; ok {
		delete(c.byThrottle, id)
		delete(c.throttleID, addr)
	}
	delete(c.acquired, addr)
}

func (c *Client) ensure(addr uint16) error {
	// Lazy M«id»+; RB1110 may take seconds to ack (see acquireTimeout).
	c.mu.Lock()
	if _, ok := c.acquired[addr]; ok {
		c.mu.Unlock()
		return nil
	}
	ch, waiting := c.pending[addr]
	var id byte
	if !waiting {
		var err error
		id, err = c.allocThrottleLocked(addr)
		if err != nil {
			c.mu.Unlock()
			return err
		}
		ch = make(chan struct{})
		c.pending[addr] = ch
	}
	c.mu.Unlock()
	if !waiting {
		key := LocoKey(addr)
		if err := c.write(mLine(id, '+', key, key)); err != nil {
			c.mu.Lock()
			c.releaseThrottleLocked(addr)
			if c.pending[addr] == ch {
				c.signal(ch)
				delete(c.pending, addr)
			}
			c.mu.Unlock()
			return err
		}
	}
	select {
	case <-ch:
		c.mu.Lock()
		fail := c.acquireErr[addr]
		delete(c.acquireErr, addr)
		_, refused := c.stealRefused[addr]
		_, ok := c.acquired[addr]
		c.mu.Unlock()
		if fail != nil {
			c.releaseThrottle(addr)
			return fail
		}
		if refused {
			c.releaseThrottle(addr)
			return ErrStealRefused
		}
		if !ok {
			c.releaseThrottle(addr)
			return ErrAcquireTimeout
		}
		return nil
	case <-time.After(acquireTimeout):
		c.acquireTimeouts.Add(1)
		c.mu.Lock()
		if c.pending[addr] == ch {
			delete(c.pending, addr)
		}
		c.releaseThrottleLocked(addr)
		c.mu.Unlock()
		return ErrAcquireTimeout
	}
}

func (c *Client) SetSpeed(addr uint16, speed uint8, forward bool, speedSteps uint8) error {
	if err := c.ensure(addr); err != nil {
		return err
	}
	id, err := c.throttleFor(addr)
	if err != nil {
		return err
	}
	// V/R stay on the specific L/S key. RB1110 honors those; only F/f for
	// F10+ require the throttle wildcard (see SendFn).
	key := LocoKey(addr)
	dir := 0
	if forward {
		dir = 1
	}
	wire := wireSpeedForSet(speed, speedSteps)
	if code, send := speedStepCode(speedSteps); send {
		c.mu.Lock()
		prev, known := c.stepMode[addr]
		need := !known || prev != code
		if need {
			c.stepMode[addr] = code
		}
		c.mu.Unlock()
		if need {
			if err := c.write(mLine(id, 'A', key, "s"+strconv.Itoa(int(code)))); err != nil {
				return err
			}
		}
	}
	if err := c.write(mLine(id, 'A', key, "R"+strconv.Itoa(dir))); err != nil {
		return err
	}
	if err := c.write(mLine(id, 'A', key, "V"+strconv.Itoa(int(wire)))); err != nil {
		return err
	}
	c.mu.Lock()
	c.speed[addr] = uint8(wire)
	c.forward[addr] = forward
	c.mu.Unlock()
	return nil
}

func (c *Client) GetSpeed(addr uint16) (uint8, bool, error) {
	if err := c.ensure(addr); err != nil {
		return 0, false, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	speed, ok := c.speed[addr]
	forward, fok := c.forward[addr]
	if !ok {
		speed = 0
	}
	if !fok {
		forward = true
	}
	return speed, forward, nil
}

// EmergencyStop sends M«id»A«key»<;>X (WiThrottle per-loco e-stop).
func (c *Client) EmergencyStop(addr uint16, forward bool) error {
	if err := c.ensure(addr); err != nil {
		return err
	}
	id, err := c.throttleFor(addr)
	if err != nil {
		return err
	}
	if err := c.write(mLine(id, 'A', LocoKey(addr), "X")); err != nil {
		return err
	}
	c.mu.Lock()
	c.speed[addr] = 1
	c.forward[addr] = forward
	c.mu.Unlock()
	return nil
}

// SendFn drives function num to the absolute state on.
//
// Wire form: f<state><num> (force) unless WithFunctionPressRelease is set,
// in which case a F1<num>/F0<num> press/release pair is sent (RB1110 ignores f).
//
// The loco key is * (all locos on this MultiThrottle instance). RB1110 applies
// F0–F9 on a specific key (M0AL9728<;>F15) but drops two-digit commands on
// that key (M0AL9728<;>F110). The same payload on * (M«id»A*<;>F110) sets
// F10–F28. Each acquired address owns its own instance ('0'–'9'), so * does
// not broadcast to other locos on this TCP session. Acquire still uses the
// specific L/S key.
func (c *Client) SendFn(addr uint16, num uint8, on bool) error {
	if num > maxFn {
		return fmt.Errorf("withrottle: function %d out of range", num)
	}
	if err := c.ensure(addr); err != nil {
		return err
	}
	id, err := c.throttleFor(addr)
	if err != nil {
		return err
	}
	if c.pressRelease {
		c.mu.Lock()
		cur := c.fn[addr]&(1<<uint(num)) != 0
		c.fnEchoQuiet[fnEchoKey{addr: addr, fn: num}] = time.Now().Add(fnEchoQuietFor)
		c.mu.Unlock()
		if cur != on {
			if err := c.write(mLine(id, 'A', fnAllKey, fmt.Sprintf("F1%d", num))); err != nil {
				return err
			}
			if err := c.write(mLine(id, 'A', fnAllKey, fmt.Sprintf("F0%d", num))); err != nil {
				return err
			}
		}
	} else {
		state := 0
		if on {
			state = 1
		}
		if err := c.write(mLine(id, 'A', fnAllKey, fmt.Sprintf("f%d%d", state, num))); err != nil {
			return err
		}
	}
	c.mu.Lock()
	c.setFnBits(addr, num, on)
	c.mu.Unlock()
	return nil
}

func (c *Client) ListFunctions(addr uint16) ([]int, error) {
	if err := c.ensure(addr); err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	bits := c.fn[addr]
	var out []int
	for i := 0; i <= maxFn; i++ {
		if bits&(1<<uint(i)) != 0 {
			out = append(out, i)
		}
	}
	return out, nil
}

func (c *Client) ReadCV() (int, error) {
	return 0, ErrUnsupported
}

func (c *Client) WriteCV() error {
	return ErrUnsupported
}

func (c *Client) SetTrackPower(on bool) error {
	bit := "0"
	if on {
		bit = "1"
	}
	return c.write("PPA" + bit)
}

func (c *Client) CleanUp() error {
	// Release each acquired loco before Q. RB1110 keeps a global table of 10
	// WiThrottle locos; Q alone can leave entries until the heartbeat expires,
	// after which the next session hits HM Max locos.
	c.mu.Lock()
	type locoID struct {
		addr uint16
		id   byte
	}
	locos := make([]locoID, 0, len(c.throttleID))
	for addr, id := range c.throttleID {
		locos = append(locos, locoID{addr: addr, id: id})
	}
	c.mu.Unlock()
	for _, l := range locos {
		_ = c.write(mLine(l.id, '-', LocoKey(l.addr), "r"))
	}
	_ = c.write("Q")
	return c.conn.Close()
}
