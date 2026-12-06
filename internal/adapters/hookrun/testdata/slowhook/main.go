// slowhook is the team hook hookrun's tests run, built once by the test:
//
//	slowhook fork <file>   starts a child that outlives it, writes the child's pid to file, then hangs
//	slowhook hang          hangs
//	slowhook exit <n> <s>  prints s and exits n
//	slowhook env           prints its environment, one NAME=value a line, and denies (exit 2)
//	slowhook flood         writes past any cap
package main

import (
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

func main() {
	switch os.Args[1] {
	case "fork":
		c := exec.Command(os.Args[0], "hang")
		if err := c.Start(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(3)
		}
		if err := os.WriteFile(os.Args[2], []byte(strconv.Itoa(c.Process.Pid)), 0o600); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(3)
		}
		hang()
	case "hang":
		hang()
	case "exit":
		fmt.Print(os.Args[3])
		n, _ := strconv.Atoi(os.Args[2])
		os.Exit(n)
	case "env":
		fmt.Print(strings.Join(os.Environ(), "\n"))
		os.Exit(2)
	case "flood":
		line := strings.Repeat("x", 1023) + "\n"
		for {
			fmt.Print(line)
		}
	}
}

// hang waits far past any test's timeout.
func hang() { time.Sleep(time.Hour) }
