package main

import (
	"log"
	"os"
)

func main() {
	// for now, count from zero
	total := 0
	// increment the total
	total++
	println(total)
	save()
	flush()
}

func flush() { panic("TODO: flush the buffer") }

func save() {
	if err := os.WriteFile("out.txt", nil, 0o600); err != nil {
		log.Printf("save: %v", err)
	}
	println("saved")
}
