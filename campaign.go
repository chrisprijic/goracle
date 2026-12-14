package goracle

import (
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"hash"
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/chrisprijic/goracle/internal/data"
)

type campaign[H, V any] struct {
	t      *testing.T
	cal    *Calibration[H, V]
	p      Property[H, V]
	reach  map[string]int
	count  int
	digest hash.Hash
	start  time.Time
}

type example[H any] struct {
	name    string
	history H
	enters  []string
	failure *Failure
	path    string
	report  *FailureReport
}

func (p Property[H, V]) campaign(t *testing.T) *campaign[H, V] {
	c := &campaign[H, V]{t: t, p: p, reach: make(map[string]int), digest: sha256.New(), start: time.Now()}
	for _, s := range slices.Concat(p.States, p.Measured) {
		c.reach[s] = 0
	}
	return c
}

func (c *campaign[H, V]) inspect(e example[H], repeat bool) example[H] {
	if e.failure != nil {
		return e
	}
	o := c.p.judge(c.t, e.history, e.enters, nil)
	if repeat {
		again := c.p.judge(c.t, e.history, e.enters, nil)
		if !data.Equal(o.Trace, again.Trace) || !data.Equal(o.States, again.States) || !data.Equal(o.Probes, again.Probes) || fmt.Sprint(o.failure) != fmt.Sprint(again.failure) {
			e.failure = failure(Unstable, "repeated history changed trace, states or verdict")
			return e
		}
	}
	e.failure = o.failure
	if c.cal != nil && e.failure == nil {
		e.failure = c.p.reject(c.t, *c.cal, []example[H]{e}, false)
	}
	if e.failure == nil || e.failure.Kind == LawViolation {
		for s := range o.States {
			c.reach[s]++
		}
		c.count++
	}
	if b, err := data.Encode(o.Trace); err != nil {
		e.failure = failure(DataError, "trace: %w", err)
	} else {
		c.digest.Write(b)
		c.digest.Write([]byte{'\n'})
	}
	return e
}

func stream(seed uint64, name string) *rand.Rand {
	key := sha256.Sum256([]byte(name))
	return rand.New(rand.NewPCG(seed, binary.LittleEndian.Uint64(key[:])))
}

func (p Property[H, V]) draw(tape *Tape, build Construction[H]) (e example[H]) {
	defer func() {
		if v := recover(); v != nil {
			e.failure = failure(GeneratorError, "panic: %v", v)
		}
	}()
	e.history = p.Generate(tape)
	if build.Build != nil {
		e.history = build.Build(e.history)
		e.enters = build.Enters
	}
	if p.Accepts != nil && !p.Accepts(e.history) {
		e.failure = failure(GeneratorError, "history outside generator domain")
	}
	return
}

func (c *campaign[H, V]) generate(seed, drawn uint64, build Construction[H], n int, path string) example[H] {
	start := 0
	var reductions []string
	if path != "" {
		parts := strings.Split(path, ":")
		start, _ = strconv.Atoi(parts[0])
		reductions = parts[1:]
		if build.Build != nil && start >= n {
			return example[H]{failure: failure(GeneratorError, "invalid construction index %d", start)}
		}
		n = start + 1
	}
	source := stream(seed, build.Name)
	bases := c.p.Bases
	if bases == 0 {
		bases = 5
	}
	for i := 0; i < n; i++ {
		if c.p.Timeout > 0 && time.Since(c.start) >= c.p.Timeout {
			return example[H]{failure: failure(TimeoutError, "campaign exceeded %s", c.p.Timeout)}
		}
		if build.Build != nil && i == bases && drawn != seed {
			source = stream(drawn, build.Name)
			for range bases {
				c.p.draw(&Tape{source: source}, build)
			}
		}
		tape := &Tape{source: source}
		e := c.p.draw(tape, build)
		if i < start {
			continue
		}
		e.path = strconv.Itoa(i)
		if path != "" && len(reductions) > 0 {
			e = c.reduce(e, tape.data, build, reductions)
		}
		e = c.inspect(e, false)
		if e.failure == nil {
			continue
		}
		if path == "" && e.failure.Kind != GeneratorError && e.failure.Law != "bounded work" {
			e = c.reduce(e, tape.data, build, nil)
		}
		e.name = fmt.Sprintf("seed %d, draw %d", seed, i)
		if build.Name != "" {
			e.name = build.Name + ", " + e.name
		}
		return e
	}
	return example[H]{}
}

func (c *campaign[H, V]) reduce(e example[H], data []byte, b Construction[H], replay []string) example[H] {
	var log FailureReport
	if replay == nil {
		log.Record(display(e.history), e.failure)
	}
	step, accepted := 0, 0
	path := e.path
	try := func(next example[H]) bool {
		step++
		if next.failure != nil || c.p.Accepts != nil && !c.p.Accepts(next.history) {
			return false
		}
		if replay != nil {
			if accepted >= len(replay) || replay[accepted] != strconv.Itoa(step) {
				return false
			}
		} else {
			if c.p.Timeout > 0 && time.Since(c.start) >= c.p.Timeout/2 {
				return false
			}
			next.failure = c.p.judge(c.t, next.history, next.enters, nil).failure
			if next.failure == nil || !log.Record(display(next.history), next.failure) {
				return false
			}
		}
		accepted++
		path += ":" + strconv.Itoa(step)
		next.name, next.path = e.name, path
		e = next
		return true
	}
	if c.p.Shrink != nil {
		for step < 512 {
			changed := false
			for _, h := range c.p.Shrink(e.history) {
				if step >= 512 {
					break
				}
				if try(example[H]{history: h, enters: e.enters}) {
					changed = true
					break
				}
			}
			if !changed {
				break
			}
		}
	} else {
		shrink(data, func(buf []byte) bool { return try(c.p.draw(&Tape{data: buf}, b)) })
	}
	if replay != nil && accepted != len(replay) {
		e.failure = failure(GeneratorError, "replay path no longer resolves")
	}
	if replay == nil {
		e.report = &log
	}
	return e
}

func (p Property[H, V]) calibrationCase(cal Calibration[H, V]) example[H] {
	for _, c := range p.Cases {
		if c.Name == cal.Case {
			return example[H]{history: c.History, enters: c.Enters}
		}
	}
	for _, b := range p.Constructed {
		if b.Name == cal.Case {
			return p.draw(&Tape{source: stream(0, p.ID+"\x00"+cal.Name)}, b)
		}
	}
	return example[H]{failure: failure(CalibrationError, "no case %q", cal.Case)}
}
