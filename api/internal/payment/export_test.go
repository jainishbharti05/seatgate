package payment

import (
	"testing"
	"uuid"

	"github.com/stretchr/testify/require"

	"github.com/jainishbharti05/seatgate/api/internal/store"
)

// Go compiles files ending in _test.go only for tests, so these two let the
// tests replay the moment between reading a payment and calling Stripe.

func (s *Service) Reload(t *testing.T, holdID uuid.UUID) store.Payment {
	t.Helper()
	id, err := s.queries.PaymentIDByHold(t.Context(), holdID)
	require.NoError(t, err)
	p, err := s.queries.GetPayment(t.Context(), id)
	require.NoError(t, err)
	return p
}

func (s *Service) CreateIntent(t *testing.T, p store.Payment) error {
	t.Helper()
	_, err := s.createIntent(t.Context(), p)
	return err
}
