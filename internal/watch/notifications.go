package watch

import "github.com/kellyson71/supaco-cli/internal/config"

func criticalEvent(kind string) bool {
	switch kind {
	case EvAuth, EvDueSoon, EvStartAsk, EvDeliverRec, EvDeliverDue, EvDeliverOpen, EvDeliverFail:
		return true
	}
	return false
}

// One alert per tick. Failed desktop delivery stays on disk for retry after restart.
func flushNotifications(send func(string, string, string) error) {
	unlock, ok := config.TryLock("watch-notify")
	if !ok {
		return
	}
	defer unlock()
	st := Load()
	for _, ev := range st.Notifications {
		relevant := ev.Kind == EvAuth && st.Auth == AuthExpired
		if it := st.Tasks[ev.TaskID]; it != nil {
			relevant = it.Pending() && !it.Ignored
		}
		if relevant && send("SUPACO · "+ev.Title, ev.Subtitle, "critical") != nil {
			return
		}
		Mutate(func(st *State) {
			kept := st.Notifications[:0]
			for _, item := range st.Notifications {
				if item.Seq != ev.Seq {
					kept = append(kept, item)
				}
			}
			st.Notifications = kept
		})
		if relevant {
			return
		}
	}
}
