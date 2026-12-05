package main

import (
	"flag"
	"fmt"
	"os"

	"citationrepair/internal/mockserver"
)

func main() {
	port := flag.Int("port", 46241, "local mock server port")
	flag.Parse()
	base := fmt.Sprintf("http://127.0.0.1:%d", *port)
	server := mockserver.New(base)
	if err := server.Start(fmt.Sprintf("127.0.0.1:%d", *port)); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Printf("mock listening on %s\n", base)
	select {}
}
