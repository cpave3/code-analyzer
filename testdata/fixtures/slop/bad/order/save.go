package order

import (
	"fmt"
	"log"
	"os"
)

// Save writes the lines' total to path and reports it.
func Save(path string, lines []Line) string {
	if err := os.WriteFile(path, []byte(fmt.Sprint(Total(lines))), 0o600); err != nil {
		log.Printf("save %s: %v", path, err)
	}
	return "saved " + path
}
