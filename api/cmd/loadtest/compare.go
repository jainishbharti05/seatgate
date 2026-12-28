package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"text/tabwriter"
)

// How loadtest/shopper.js reports a card that was accepted for a purchase that
// then failed. The money is never taken, but the shopper has no seats.
const (
	// paidTooLate means that their time was over. It happens with every version.
	paidTooLate = "paid_too_late"
	// seatAlreadySold means that they were in time, or nearly, and someone else
	// was sold the seats that they were promised.
	seatAlreadySold = "seat_already_sold"
)

// compared and troubles are the runs of `make load-compare`. loadtest/compare.sh
// uses the same names for its folders. docs/adr/0010 has the design.
var (
	compared = []struct{ name, title string }{
		{"postgres", "A  Postgres holds"},
		{"redis-checked", "B  Redis locks, checked by Postgres"},
		{"redis-unchecked", "C  Redis locks only"},
	}
	troubles = []struct{ name, title string }{
		{"normal", "normal"},
		{"slow", "slow payments"},
		{"restart", "slow payments, Redis restart"},
	}
)

// compareRow is the result of one run.
type compareRow struct {
	Sold         int      `json:"sold"`         // seats
	SoldTwice    int      `json:"sold_twice"`   // seats that several shoppers were told they have
	AlreadySold  int      `json:"already_sold"` // shoppers with seatAlreadySold
	TooLate      int      `json:"too_late"`     // shoppers with paidTooLate
	HoldP50      float64  `json:"hold_p50_ms"`
	HoldP95      float64  `json:"hold_p95_ms"`
	ServerErrors float64  `json:"server_errors"` // from 0 to 1
	Failed       []string `json:"failed"`        // checks
}

// speed is what cmd/lockbench measures: how many per second, without HTTP.
type speed struct {
	Holds    float64 `json:"holds"`
	Refusals float64 `json:"refusals"`
}

func newCompareRow(r run, k6 summary) compareRow {
	row := compareRow{HoldP50: k6.value("hold_ms", "med"), HoldP95: k6.value("hold_ms", "p(95)"), ServerErrors: r.serverErrors}
	owners := map[int64]int{}
	for _, s := range r.shoppers {
		switch s.Outcome {
		case confirmed:
			for _, seat := range s.SeatIDs {
				owners[seat]++
			}
		case seatAlreadySold:
			row.AlreadySold++
		case paidTooLate:
			row.TooLate++
		}
	}
	row.Sold = len(owners)
	for _, n := range owners {
		if n > 1 {
			row.SoldTwice++
		}
	}
	for _, result := range check(r) {
		if len(result.problems) > 0 {
			row.Failed = append(row.Failed, result.name)
		}
	}
	return row
}

// writeCompareTable prints all runs and says whether they went as expected. It
// is expected that C sells seats twice. If it doesn't, the runs were too easy.
func writeCompareTable(out io.Writer, folder, machine, commit, users string) error {
	var problems []string
	fmt.Fprintf(out, "\n%s shoppers for 500 seats in each run\nCommit %s on %s, with k6 on the same machine\n\n", users, commit, machine)
	table := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(table, "Who owns a seat\tRun\tSeats sold\tSold twice\tPaid, already sold\tPaid too late\tHold p50\tHold p95\tServer errors")
	for i, owner := range compared {
		soldTwice := 0
		for _, trouble := range troubles {
			var row compareRow
			if err := readJSON(filepath.Join(folder, owner.name, trouble.name, "row.json"), &row); err != nil {
				return err
			}
			fmt.Fprintf(table, "%s\t%s\t%d\t%d\t%d\t%d\t%.1f ms\t%.1f ms\t%.2f%%\n", owner.title, trouble.title,
				row.Sold, row.SoldTwice, row.AlreadySold, row.TooLate, row.HoldP50, row.HoldP95, 100*row.ServerErrors)
			soldTwice += row.SoldTwice
			if i == 0 && len(row.Failed) > 0 {
				problems = append(problems, fmt.Sprintf("A, %s: %s", trouble.title, strings.Join(row.Failed, ", ")))
			}
		}
		switch {
		case owner.name != "redis-unchecked" && soldTwice > 0:
			problems = append(problems, fmt.Sprintf("%s: %d seats were sold twice", owner.title, soldTwice))
		case owner.name == "redis-unchecked" && soldTwice == 0:
			problems = append(problems, owner.title+": no seat was sold twice, so these runs prove nothing about the others")
		}
	}
	table.Flush()

	fmt.Fprintln(out, "\nAs fast as possible, 40 callers at once, without HTTP:")
	fmt.Fprintln(table, "Who owns a seat\tHeld and released per second\tRefused per second")
	for _, owner := range compared {
		var s speed
		if err := readJSON(filepath.Join(folder, owner.name, "speed.json"), &s); err != nil {
			return err
		}
		fmt.Fprintf(table, "%s\t%.0f\t%.0f\n", owner.title, s.Holds, s.Refusals)
	}
	table.Flush()
	fmt.Fprintln(out)
	for _, problem := range slices.Compact(problems) {
		fmt.Fprintln(out, "  FAIL", problem)
	}
	if len(problems) > 0 {
		return errFailed
	}
	fmt.Fprintln(out, "  ok   Only the version without a final check in Postgres sold seats twice")
	return nil
}

func readJSON(path string, into any) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, into)
}
