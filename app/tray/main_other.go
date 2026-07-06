//go:build !windows

package main

import "fmt"

// The tray app targets Windows. This stub keeps the workspace building on other
// platforms.
func main() {
	fmt.Println("pbsbackup-tray is only supported on Windows")
}
