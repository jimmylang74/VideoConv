package main

import "testing"

func TestPickQueueWithoutSelection(t *testing.T) {
	a, b, c := &VideoItem{Name: "a"}, &VideoItem{Name: "b"}, &VideoItem{Name: "c", SkipAlways: true}
	got := pickQueue([]*VideoItem{a, b, c}, nil)
	if len(got) != 2 || got[0] != a || got[1] != b {
		t.Fatalf("got %v, want [a b]", names(got))
	}
}

func TestPickQueueSelectedOnly(t *testing.T) {
	a, b, c, d := &VideoItem{Name: "a"}, &VideoItem{Name: "b"}, &VideoItem{Name: "c"}, &VideoItem{Name: "d"}
	items := []*VideoItem{a, b, c, d}

	got := pickQueue(items, []int{2})
	if len(got) != 1 || got[0] != c {
		t.Fatalf("got %v, want [c]", names(got))
	}

	got = pickQueue(items, []int{3, 1, 1})
	if len(got) != 2 || got[0] != d || got[1] != b {
		t.Fatalf("got %v, want [d b]", names(got))
	}
}

func TestPickQueueIgnoresSkippedAndInvalid(t *testing.T) {
	a, b := &VideoItem{Name: "a", SkipAlways: true}, &VideoItem{Name: "b"}
	items := []*VideoItem{a, b}

	got := pickQueue(items, []int{0, 1, 99, -3})
	if len(got) != 1 || got[0] != b {
		t.Fatalf("got %v, want [b]", names(got))
	}
	if got := pickQueue(items, []int{0}); len(got) != 0 {
		t.Fatalf("got %v, want empty", names(got))
	}
}

func names(items []*VideoItem) []string {
	out := make([]string, len(items))
	for i, it := range items {
		out[i] = it.Name
	}
	return out
}
