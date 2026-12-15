package model

import "testing"

func testTrack(id string) Track {
	return Track{ID: id, Name: "Track " + id}
}

func TestQueueStartsEmpty(t *testing.T) {
	q := NewQueue()

	if !q.IsEmpty() {
		t.Fatal("new queue is not empty")
	}
	if q.Len() != 0 {
		t.Fatalf("Len() = %d, want 0", q.Len())
	}
	if q.Current() != nil {
		t.Fatal("Current() returned a track for an empty queue")
	}
}

func TestSetQueueCopiesTracksAndSelectsStartIndex(t *testing.T) {
	tracks := []Track{testTrack("a"), testTrack("b"), testTrack("c")}
	q := NewQueue()

	q.SetQueue(tracks, 1)
	tracks[1].Name = "mutated"

	if q.Len() != 3 {
		t.Fatalf("Len() = %d, want 3", q.Len())
	}
	if got := q.Current(); got == nil || got.ID != "b" || got.Name == "mutated" {
		t.Fatalf("Current() = %#v, want copied track b", got)
	}
}

func TestSetQueueClampsTooLargeStartIndex(t *testing.T) {
	q := NewQueue()
	q.SetQueue([]Track{testTrack("a"), testTrack("b")}, 99)

	if got := q.Current(); got == nil || got.ID != "a" {
		t.Fatalf("Current() = %#v, want first track", got)
	}
}

func TestNextStopsAtEndWithoutRepeat(t *testing.T) {
	q := NewQueue()
	q.SetQueue([]Track{testTrack("a"), testTrack("b")}, 0)

	if got := q.Next(); got == nil || got.ID != "b" {
		t.Fatalf("first Next() = %#v, want b", got)
	}
	if got := q.Next(); got != nil {
		t.Fatalf("second Next() = %#v, want nil", got)
	}
	if got := q.Current(); got == nil || got.ID != "b" {
		t.Fatalf("Current() after end = %#v, want b", got)
	}
}

func TestNextRepeatsContext(t *testing.T) {
	q := NewQueue()
	q.SetQueue([]Track{testTrack("a"), testTrack("b")}, 1)
	q.Repeat = RepeatContext

	if got := q.Next(); got == nil || got.ID != "a" {
		t.Fatalf("Next() = %#v, want wrapped first track", got)
	}
}

func TestNextRepeatsTrack(t *testing.T) {
	q := NewQueue()
	q.SetQueue([]Track{testTrack("a"), testTrack("b")}, 0)
	q.Repeat = RepeatTrack

	if got := q.Next(); got == nil || got.ID != "a" {
		t.Fatalf("Next() = %#v, want same track", got)
	}
}

func TestPreviousBehavior(t *testing.T) {
	q := NewQueue()
	q.SetQueue([]Track{testTrack("a"), testTrack("b")}, 1)

	if got := q.Previous(); got == nil || got.ID != "a" {
		t.Fatalf("Previous() = %#v, want a", got)
	}
	if got := q.Previous(); got == nil || got.ID != "a" {
		t.Fatalf("Previous() at start = %#v, want a", got)
	}

	q.Repeat = RepeatContext
	if got := q.Previous(); got == nil || got.ID != "b" {
		t.Fatalf("Previous() with repeat context = %#v, want b", got)
	}
}

func TestRepeatModeCyclesAndFormats(t *testing.T) {
	if RepeatOff.String() != "Off" {
		t.Fatalf("RepeatOff.String() = %q", RepeatOff.String())
	}
	if RepeatOff.Next() != RepeatContext {
		t.Fatal("RepeatOff.Next() did not return RepeatContext")
	}
	if RepeatContext.Next() != RepeatTrack {
		t.Fatal("RepeatContext.Next() did not return RepeatTrack")
	}
	if RepeatTrack.Next() != RepeatOff {
		t.Fatal("RepeatTrack.Next() did not return RepeatOff")
	}
}

func TestQueueEditsFollowThePlayingOccurrence(t *testing.T) {
	q := NewQueue()
	q.Insert(0, testTrack("a"), testTrack("b"), testTrack("a"))
	if q.Current() != nil || q.Len() != 3 {
		t.Fatal("adding to an empty queue started playback")
	}
	q.Index = 2
	q.Insert(1, testTrack("c"))
	if q.Index != 3 {
		t.Fatal("insert lost the second occurrence")
	}
	q.Move(3, 0)
	q.Move(2, 0)
	if q.Index != 1 || q.Current().ID != "a" {
		t.Fatal("moving across playing row changed current song")
	}
	q.Remove(0)
	if q.Index != 0 || q.Len() != 3 {
		t.Fatal("removing earlier song skipped a row")
	}
	q.Repeat = RepeatTrack
	if q.Skip() == nil || q.Index != 1 || q.Repeat != RepeatTrack {
		t.Fatal("manual skip stuck in repeat")
	}
	q.Remove(1)
	if q.Current() != nil {
		t.Fatal("current track still selected after removal")
	}
}

func TestQueueShuffleTogglePreservesCurrentAndRestoresOrder(t *testing.T) {
	tracks := []Track{
		testTrack("1"), testTrack("2"), testTrack("3"),
		testTrack("4"), testTrack("5"), testTrack("6"),
	}
	q := NewQueue()
	q.SetQueue(tracks, 2) // playing "3"

	n := q.SetShuffle(true)
	if !q.Shuffle || n != 5 {
		t.Fatalf("SetShuffle(true) -> Shuffle=%v n=%d, want true, 5", q.Shuffle, n)
	}
	if q.Index != 0 || q.Current() == nil || q.Current().ID != "3" {
		t.Fatalf("current track moved: index=%d current=%v", q.Index, q.Current())
	}
	if q.Len() != 6 {
		t.Fatalf("Len() = %d, want 6", q.Len())
	}

	// Turning shuffle off restores original order while staying on "3" (index 2).
	q.SetShuffle(false)
	if q.Shuffle {
		t.Fatal("Shuffle still true after SetShuffle(false)")
	}
	if q.Index != 2 || q.Current() == nil || q.Current().ID != "3" {
		t.Fatalf("restored index=%d current=%v, want index 2 (track 3)", q.Index, q.Current())
	}
	for i, want := range tracks {
		if q.Tracks[i].ID != want.ID {
			t.Fatalf("Tracks[%d] = %s, want %s", i, q.Tracks[i].ID, want.ID)
		}
	}
}

func TestQueueSetQueueShuffledAndRepeatWrapReshuffles(t *testing.T) {
	tracks := []Track{testTrack("a"), testTrack("b"), testTrack("c"), testTrack("d")}
	q := NewQueue()
	q.SetQueueShuffled(tracks, 2)
	if !q.Shuffle || q.Index != 0 || q.Current().ID != "c" {
		t.Fatalf("SetQueueShuffled(startIdx=2) failed: shuffle=%v idx=%d cur=%v", q.Shuffle, q.Index, q.Current())
	}

	// Wrap-around on RepeatContext avoids playing the just-finished track twice in a row.
	q.Repeat = RepeatContext
	q.Index = q.Len() - 1
	lastID := q.Current().ID
	next := q.Next()
	if next == nil || q.Index != 0 || next.ID == lastID {
		t.Fatalf("wrap-around repeated last track %s: next=%v idx=%d", lastID, next, q.Index)
	}

	// startIdx < 0 shuffles all tracks including opener.
	q.SetQueueShuffled(tracks, -1)
	if !q.Shuffle || q.Index != 0 || q.Len() != 4 {
		t.Fatalf("SetQueueShuffled(startIdx=-1) failed: %+v", q)
	}
}
