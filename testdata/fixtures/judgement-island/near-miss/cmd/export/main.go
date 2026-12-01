// Command export is new: main is an entry point, so what it runs is wired.
package main

import "fmt"

func main() { fmt.Println(run()) }

func run() string { return banner() + "done" }

func banner() string { return "export: " }
