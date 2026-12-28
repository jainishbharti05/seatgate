package event

import (
	"cmp"
	"context"
	"math/rand/v2"
	"slices"
	"uuid"
)

// maxGroups is how many groups of seats Together finds. More would send people
// to worse seats, and fewer would send a crowd to the same ones.
const maxGroups = 5

// SeatsTogether suggests free seats side by side: a few good groups of count
// seats in random order, so that people who ask at the same moment don't all go
// for the same ones. It promises nothing, and only holding the seats does.
// A sectionID of 0 means anywhere.
func (s *Service) SeatsTogether(ctx context.Context, eventID uuid.UUID, count int, sectionID int64) ([][]int64, error) {
	m, err := s.SeatMap(ctx, eventID)
	if err != nil {
		return nil, err
	}
	if sectionID != 0 {
		m.Sections = slices.DeleteFunc(m.Sections, func(sec Section) bool { return sec.ID != sectionID })
	}
	groups := Together(m.Sections, count)
	rand.Shuffle(len(groups), func(i, j int) { groups[i], groups[j] = groups[j], groups[i] })
	return groups, nil
}

// Together returns the ids of up to maxGroups groups of count free neighbours,
// the best group first. No two groups share a seat.
func Together(sections []Section, count int) [][]int64 {
	type group struct {
		seats []Seat
		// How far it is from the best place, where a row further back is as bad as
		// a seat further to the side. It is doubled, to stay a whole number.
		distance int
	}
	var all []group
	rowsInFront := 0
	for _, section := range sections {
		for _, row := range section.Rows {
			for start := range len(row.Seats) - count + 1 {
				seats := row.Seats[start : start+count]
				if !freeNeighbours(seats) {
					continue
				}
				end := len(row.Seats) - (start + count)
				all = append(all, group{seats, 2*rowsInFront + max(start-end, end-start)})
			}
			rowsInFront++
		}
	}
	// Stable, so of two equally good groups the one further in front wins.
	slices.SortStableFunc(all, func(a, b group) int { return cmp.Compare(a.distance, b.distance) })

	best := [][]int64{} // not nil, because nil becomes null in JSON
	used := map[int64]bool{}
	for _, g := range all {
		if len(best) == maxGroups {
			break
		}
		if slices.ContainsFunc(g.seats, func(seat Seat) bool { return used[seat.ID] }) {
			continue
		}
		ids := make([]int64, count)
		for i, seat := range g.seats {
			ids[i] = seat.ID
			used[seat.ID] = true
		}
		best = append(best, ids)
	}
	return best
}

// freeNeighbours also looks at the numbers, because a row can have a gap where
// there is no seat.
func freeNeighbours(seats []Seat) bool {
	for i, seat := range seats {
		if seat.State != "available" || seat.Number != seats[0].Number+int32(i) {
			return false
		}
	}
	return true
}
