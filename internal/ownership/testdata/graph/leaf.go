package graph

func Helper(n int) int { return Leaf(n) }

func Leaf(n int) int { return n + limit }

// limit is package data that Leaf reads, derived from another constant.
var limit = base * 2

const base = 5

var registry = map[string]func(int) int{}
