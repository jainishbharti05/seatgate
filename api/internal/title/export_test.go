package title

import "time"

// Expire makes the next request read the list again.
func (s *Service) Expire() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.next = time.Time{}
}
