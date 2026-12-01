package report

import (
	"strconv"
	"strings"
)

// writeCSV and csvRow use each other, and nothing else uses them.
func writeCSV(rows []Row) string {
	var b strings.Builder
	for _, r := range rows {
		b.WriteString(csvRow(r))
	}
	return b.String()
}

func csvRow(r Row) string { return r.Name + "," + strconv.Itoa(r.Count) + "\n" }
