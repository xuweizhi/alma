package herdr

import (
	"strings"
	"time"

	"github.com/yetone/alma/server-go/internal/jsonx"
)

// clearAgyDraft empties agy's input box before text goes into it: what was
// left in the box, the person's words or a command whose Enter was lost, went
// out in one with it, "/compact/compact" (GitHub: #1791). Esc would stop the
// agent, so the keys are agy_queue_take.go's.
func (s *CoreSource) clearAgyDraft(address, screen string, term *jsonx.Object) error {
	if WaitsOnPerson(screen) || PickerOpen(screen) {
		return nil
	}
	box, _, ok := agyBox(screen)
	if !ok || len(box) == 0 {
		return nil
	}
	n := 2*len(box) + 4
	if err := s.typeInto(address, strings.Repeat("\x15", n)+strings.Repeat("\x0b", n), term); err != nil {
		return err
	}
	s.sleep(120)
	return nil
}

// agyTook sees a typed command leave agy's input box. Its list of commands
// opens as one is typed, and an Enter that comes while it does only picks the
// row: the command is whole in the box and waits for another.
func (s *CoreSource) agyTook(address, text string, term *jsonx.Object, timeout time.Duration) error {
	for range SubmitTries {
		for waited := 0; ; waited += enterPollMS {
			s.sleep(enterPollMS)
			screen, ok := s.readText(address, timeout)
			if !ok {
				return nil
			}
			if box, _, ok := agyBox(screen); !ok || !agyHolds(box, text) {
				return nil
			}
			if waited >= enterWatchMS {
				break
			}
		}
		if err := s.typeInto(address, "\r", term); err != nil {
			return err
		}
		s.typed(address)
	}
	return &RPCError{Code: "not_submitted", Message: NotSubmittedMessage}
}
