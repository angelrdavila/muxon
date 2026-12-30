// Program plays a program in a terminal that behaves the same on every system. It is not
// a part of the test program, because on Windows a library of FluidUI takes the console
// away from that one.
package main

import (
	"bufio"
	"fmt"
	"os"
	"strings"
	"time"
)

func main() {
	if err := takeSequences(); err != nil {
		fmt.Println(err)
		os.Exit(1)
	}
	switch os.Getenv("MUXON_TEST_PROGRAM") {
	case "endless":
		out := bufio.NewWriter(os.Stdout)
		for i := 0; ; i++ {
			if _, err := fmt.Fprintf(out, "line %d\n", i); err != nil {
				os.Exit(1)
			}
		}
	case "burst":
		fmt.Print(strings.Repeat(strings.Repeat("x", 59)+"\n", 10_000) + "last line\n")
	case "pieces":
		for _, b := range []byte("\x1b[31mréd\x1b[0m 日本 \x1b]777;fluidui;cat;go\x07\x1b[1;4Hstill shown") {
			_, _ = os.Stdout.Write([]byte{b})
			time.Sleep(time.Millisecond)
		}
		time.Sleep(time.Minute)
	}
}
