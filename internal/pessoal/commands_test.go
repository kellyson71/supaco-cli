package pessoal

import (
	"errors"
	"testing"
)

func TestDeliveryAcknowledgementSurvivesNetworkFailure(t *testing.T) {
	t.Setenv("SUPACO_DIR", t.TempDir())
	a := acknowledgement{Command: Command{ID: "a", At: 123}, Status: "done", Detail: "confirmed"}
	queueAcknowledgement(a)
	if err := flushAcknowledgements(func(acknowledgement) error { return errors.New("offline") }); err == nil {
		t.Fatal("expected network error")
	}
	if len(readAcknowledgements()) != 1 {
		t.Fatal("lost outcome")
	}
	calls := 0
	if err := flushAcknowledgements(func(got acknowledgement) error {
		calls++
		if got.Status != "done" || got.Command.At != 123 {
			t.Fatal(got)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if len(readAcknowledgements()) != 0 || calls != 1 {
		t.Fatal("acknowledgement not cleared")
	}
}
func TestOldAcknowledgementDoesNotOverwriteNewAttempt(t *testing.T) {
	t.Setenv("SUPACO_DIR", t.TempDir())
	queueAcknowledgement(acknowledgement{Command: Command{ID: "a", At: 123}, Status: "done"})
	if err := flushAcknowledgements(func(acknowledgement) error { return &commandHTTPError{Status: 409, Op: "cmdstatus"} }); err != nil {
		t.Fatal(err)
	}
	if len(readAcknowledgements()) != 0 {
		t.Fatal("obsolete acknowledgement retained")
	}
}
