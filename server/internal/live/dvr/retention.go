package dvr

import (
	"context"
	"fmt"
)

// The retention (11 8.2, A-4, E-28-47 (a), LTV-019.14, .18): the only automatic deletion of
// recordings. A recording goes when the period its profile chose (7, 14, 30 or 90 days after its
// end) is over; never a kept, a running or a waiting one, never one that a live session plays, and
// never because a quota or a location is full. The suggestion of the administration is only a
// prefill: without a stored period nothing goes (factory: 0 deletions).

// Retention moves the recordings whose period is over to deleting and queues the purge; it
// answers their number.
func (s *Service) Retention(ctx context.Context) (int, error) {
	n, err := s.write.DvpRetention(ctx, s.o.Clock.Now().UnixMilli())
	if err != nil {
		return 0, fmt.Errorf("live recording retention: %w", err)
	}
	if n > 0 {
		s.enqueuePurge(ctx)
	}
	return int(n), nil
}
