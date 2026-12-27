package waitroom

import "time"

// ForgetFreshness makes every remembered event old enough to be read again.
func (r *Room) ForgetFreshness() {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, e := range r.events {
		e.readAt = time.Time{}
	}
}
