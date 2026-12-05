// Command makedefault generates assets/default.dadu from the built-in first
// launch template. Run it from the backend directory:
//
//	go run ./cmd/makedefault
package main

import (
	"fmt"
	"os"

	"dadu/internal/lesson"
)

func main() {
	target := "../assets/default.dadu"
	if len(os.Args) > 1 {
		target = os.Args[1]
	}
	if err := lesson.NewDefault().SaveAs(target); err != nil {
		fmt.Fprintf(os.Stderr, "generate default lesson: %v\n", err)
		os.Exit(1)
	}
	fmt.Printf("wrote %s\n", target)
}
