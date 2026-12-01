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
	println(newBox().n)
	flush()
}

func flush() { panic("TODO: flush the buffer") }

func save() {
	if err := os.WriteFile("out.txt", nil, 0o600); err != nil {
		log.Printf("save: %v", err)
	}
	println("saved")
}

type box struct{ n int }

func newBox() *box {
	b := &box{n: 1}
	if b == nil {
		return nil
	}
	return b
}
