package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestCompareRowCountsWhatShoppersWereTold(t *testing.T) {
	r := cleanRun()
	r.shoppers[1].SeatIDs = []int64{1, 2} // both were already sold to shopper 1
	r.shoppers[2].Outcome, r.shoppers[3].Outcome = seatAlreadySold, paidTooLate
	k6 := summary{}
	require.NoError(t, json.Unmarshal([]byte(metrics), &k6))

	row := newCompareRow(r, k6)
	require.Equal(t, 2, row.SoldTwice)
	require.Equal(t, 2, row.Sold)
	require.Equal(t, 1, row.AlreadySold)
	require.Equal(t, 1, row.TooLate)
	require.InDelta(t, 21.5, row.HoldP95, 0)
	require.Contains(t, row.Failed, checkSoldTwice)
	require.Empty(t, newCompareRow(cleanRun(), k6).Failed)
}

// writeComparison writes the files of a comparison that went as expected.
func writeComparison(t *testing.T, change func(rows map[string]*compareRow)) string {
	t.Helper()
	rows := map[string]*compareRow{}
	for _, owner := range compared {
		for _, trouble := range troubles {
			rows[owner.name+"/"+trouble.name] = &compareRow{Sold: 500, HoldP50: 1, HoldP95: 2}
		}
	}
	rows["redis-checked/restart"].AlreadySold = 77
	rows["redis-unchecked/restart"].SoldTwice = 88
	rows["redis-unchecked/restart"].Failed = []string{checkSoldTwice}
	if change != nil {
		change(rows)
	}
	dir := t.TempDir()
	write := func(path string, v any) {
		data, err := json.Marshal(v)
		require.NoError(t, err)
		require.NoError(t, os.MkdirAll(filepath.Dir(filepath.Join(dir, path)), 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(dir, path), data, 0o600))
	}
	for name, row := range rows {
		write(name+"/row.json", row)
	}
	for _, owner := range compared {
		write(owner.name+"/speed.json", speed{Holds: 1234, Refusals: 5678})
	}
	return dir
}

func TestCompareTable(t *testing.T) {
	var out bytes.Buffer
	require.NoError(t, writeCompareTable(&out, writeComparison(t, nil), "a test machine", "abc1234", "300"))
	for _, want := range []string{"77", "88", "1234", "5678", "a test machine", "abc1234", "300 shoppers"} {
		require.Contains(t, out.String(), want)
	}
}

func TestCompareTableNoticesSurprises(t *testing.T) {
	cases := map[string]struct {
		change func(map[string]*compareRow)
		says   string
	}{
		"Postgres holds oversell": {func(rows map[string]*compareRow) {
			rows["postgres/slow"].SoldTwice = 1
		}, "A"},
		"any other check fails with Postgres holds": {func(rows map[string]*compareRow) {
			rows["postgres/normal"].Failed = []string{checkCaptures}
		}, checkCaptures},
		"the constraint doesn't stop overselling": {func(rows map[string]*compareRow) {
			rows["redis-checked/restart"].SoldTwice = 1
		}, "B"},
		// Then the runs were too easy, and a clean result of A proves nothing.
		"nothing oversells even without a constraint": {func(rows map[string]*compareRow) {
			rows["redis-unchecked/restart"].SoldTwice = 0
		}, "C"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			var out bytes.Buffer
			require.ErrorIs(t, writeCompareTable(&out, writeComparison(t, c.change), "", "", "300"), errFailed)
			require.Regexp(t, "FAIL.*"+c.says, out.String())
		})
	}
	var out bytes.Buffer
	require.Error(t, writeCompareTable(&out, t.TempDir(), "", "", "300"), "a missing run must not look like a good one")
}
