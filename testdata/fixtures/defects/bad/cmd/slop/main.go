package main

func main() {
	// for now, count from zero
	total := 0
	// increment the total
	total++
	println(total)
	flush()
}

func flush() { panic("TODO: flush the buffer") }
