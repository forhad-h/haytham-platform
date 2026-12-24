package terminal

import (
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestAuditRecordsOutputForReplay(t *testing.T) {
	a := &Audit{Dir: t.TempDir()}
	run := uuid.New()
	s, err := a.Start(run, "trainee", "trainee", "pod-1")
	if err != nil {
		t.Fatal(err)
	}
	s.Input([]byte("ls\n"))
	s.OutputData([]byte("file-a\nfile-b\n"))
	s.Resize(Size{Cols: 80, Rows: 24})
	s.OutputData([]byte("$ "))
	s.End("done")

	events, err := a.Events(run, s.ID)
	if err != nil {
		t.Fatal(err)
	}
	var inputs, outputs int
	var replay strings.Builder
	for _, e := range events {
		switch e.Type {
		case "input":
			inputs++
		case "output":
			outputs++
			replay.WriteString(e.Data)
		}
	}
	if inputs != 1 || outputs != 2 {
		t.Fatalf("events: inputs=%d outputs=%d, want 1/2", inputs, outputs)
	}
	if replay.String() != "file-a\nfile-b\n$ " {
		t.Fatalf("replay reconstruction = %q", replay.String())
	}
}

func TestAuditOutputCap(t *testing.T) {
	a := &Audit{Dir: t.TempDir()}
	run := uuid.New()
	s, _ := a.Start(run, "u", "trainee", "p")
	chunk := make([]byte, 64<<10) // 64 KiB frames, as a real terminal streams
	for i := 0; i < 96; i++ {     // 6 MiB > OutputCap (4 MiB)
		s.OutputData(chunk)
	}
	s.End("done")

	events, err := a.Events(run, s.ID)
	if err != nil {
		t.Fatal(err)
	}
	stored := 0
	var endBytesOut int64
	for _, e := range events {
		if e.Type == "output" {
			stored += len(e.Data)
		}
		if e.Type == "end" {
			endBytesOut = e.BytesOut
		}
	}
	if stored > OutputCap {
		t.Fatalf("stored %d output bytes, over cap %d", stored, OutputCap)
	}
	if endBytesOut != 6<<20 {
		t.Fatalf("counted bytes_out = %d, want all 6 MiB", endBytesOut)
	}
}

func TestAnnotationsRoundTrip(t *testing.T) {
	a := &Audit{Dir: t.TempDir()}
	run := uuid.New()
	s, _ := a.Start(run, "u", "trainee", "p")
	s.End("done")

	if _, err := a.AddAnnotation(run, s.ID, Annotation{AtMs: 5000, Text: "privilege escalation here", Author: "ins"}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.AddAnnotation(run, s.ID, Annotation{AtMs: 1000, Text: "recon starts", Author: "ins"}); err != nil {
		t.Fatal(err)
	}
	notes, err := a.Annotations(run, s.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(notes) != 2 || notes[0].AtMs != 1000 || notes[1].AtMs != 5000 {
		t.Fatalf("annotations not sorted by timeline: %+v", notes)
	}
	if notes[0].ID == uuid.Nil || notes[0].CreatedAt.IsZero() {
		t.Fatalf("annotation not stamped: %+v", notes[0])
	}
}

func TestAnnotateUnknownSession(t *testing.T) {
	a := &Audit{Dir: t.TempDir()}
	if _, err := a.AddAnnotation(uuid.New(), uuid.New(), Annotation{Text: "x"}); !errors.Is(err, ErrNoSession) {
		t.Fatalf("expected ErrNoSession, got %v", err)
	}
	// Annotations for a session with no notes file is empty, not an error.
	notes, err := a.Annotations(uuid.New(), uuid.New())
	if err != nil || len(notes) != 0 {
		t.Fatalf("expected empty annotations, got %v %v", notes, err)
	}
}
