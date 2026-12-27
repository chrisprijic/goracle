package goracle

import (
	"fmt"
	"slices"
)

// These events are about a price that can come from a cache, and that the
// shop can refresh. The answer is the same either way, so only probes in the
// code tell.
const (
	asksAgain      event = "asks for the same price again, so the model expects the cache"
	hitsCache      event = "the cache's probe says that the price came from there"
	missesCache    event = "the cache's probe says that it did not"
	claimsCache    event = "the test itself says that the price came from the cache"
	asksNextDay    event = "asks on the next day, so the model expects a refresh"
	refreshesPrice event = "the refresh's probe says that the price was refreshed"
	keepsPrice     event = "the refresh's probe says that it was not"
	usesNetwork    event = "a probe that no state is tied to is called"
)

// A tiedState is a state that a probe tells. The model expects it when its
// event expected happens, whatever the driver does.
type tiedState struct {
	name, probe               string
	expected, entered, missed event
}

// tiedStates are in the order in which a pretend property declares them.
var tiedStates = []tiedState{
	{"from cache", "prices#from cache", asksAgain, hitsCache, missesCache},
	{"refreshed", "prices#refreshed", asksNextDay, refreshesPrice, keepsPrice},
}

// probeCall is the call that the event makes, if it makes one.
func probeCall(e event) (name string, entered, ok bool) {
	for _, s := range tiedStates {
		if e == s.entered || e == s.missed {
			return s.probe, e == s.entered, true
		}
	}
	return "prices#network", true, e == usesNetwork
}

// disagreement is why the probe and the model differ about s, or empty when
// they agree.
func (s tiedState) disagreement(planned []event, happened map[event]bool) string {
	expected, entered := slices.Contains(planned, s.expected), happened[s.entered]
	switch {
	case expected == entered:
		return ""
	case entered:
		return s.name + ": not predicted"
	case happened[s.missed]:
		return s.name + ": reached with a false condition"
	}
	return s.name + ": never reached"
}

// disagreementIn is the disagreement that the runner's text is about.
func disagreementIn(text string) string {
	for _, s := range tiedStates {
		switch text {
		case fmt.Sprintf("probe %s was entered, but the model predicts that this history does not enter %q", s.probe, s.name):
			return s.name + ": not predicted"
		case fmt.Sprintf("the model predicts that this history enters %q, but probe %s was reached with a false condition", s.name, s.probe):
			return s.name + ": reached with a false condition"
		case fmt.Sprintf("the model predicts that this history enters %q, but probe %s was never reached", s.name, s.probe):
			return s.name + ": never reached"
		}
	}
	return text
}
