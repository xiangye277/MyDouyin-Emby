package main

import (
	"fmt"
	"os"

	"douyin/internal/media"
)

func main() {
	f, err := media.Open(os.Args[1])
	if err != nil {
		fmt.Println("media.Open:", err)
		return
	}
	fmt.Printf("media.Open: %dx%d %v\n", f.W, f.H, f.Duration)
	f.Close()
}
