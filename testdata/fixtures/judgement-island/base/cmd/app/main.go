// Command app prints a report.
package main

import (
	"fmt"

	"example.com/island/internal/report"
)

func main() {
	format := "%s"
	fmt.Printf(format, report.Render([]report.Row{{Name: "a", Count: 1}}))
}
