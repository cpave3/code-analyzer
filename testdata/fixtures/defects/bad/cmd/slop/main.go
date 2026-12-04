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
	// save()
	// flush()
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

// ready alternates && and || four levels deep: readability/mixed-condition.
var ready = func(paid, packed, held, express bool) bool {
	return paid && (packed || (express && !held)) || express && held
}

// positive spells out its condition's value: readability/redundant-boolean.
var positive = func(n int) bool {
	if n > 0 {
		return true
	}
	return false
}

// unit's branches are the same: readability/identical-branches.
var unit = func(n int) string {
	if n > 1 {
		return "item"
	} else {
		return "item"
	}
}

// doubled names its result only to return it: readability/immediate-return.
var doubled = func(n int) int {
	d := n * 2
	return d
}

// remove logs the error and returns it too: lost-errors/log-and-rethrow.
var remove = func() error {
	if err := os.Remove("out.txt"); err != nil {
		log.Printf("remove: %v", err)
		return err
	}
	return nil
}
