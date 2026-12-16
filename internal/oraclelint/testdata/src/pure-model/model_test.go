package quota_test

import "math/rand"

func predict(n int, _ trace) trace { return trace{{Checkpoint: "n", Value: jitter(n)}} }

func jitter(n int) int { return n + rand.Intn(2) }
