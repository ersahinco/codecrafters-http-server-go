package main

import (
	"fmt"
	"net"
	"os"
)

func main() {
	fmt.Println("Server listening on :4221")

	l, err := net.Listen("tcp", "0.0.0.0:4221")
	if err != nil {
		fmt.Println("Failed to bind to port 4221:", err)
		os.Exit(1)
	}
	defer l.Close()

	for {
		conn, err := l.Accept()
		if err != nil {
			// transient accept error? keep serving
			fmt.Println("Accept error:", err)
			continue
		}

		// handle each client concurrently
		go func(c net.Conn) {
			defer c.Close()
			fmt.Println("New client:", c.RemoteAddr())

			// For this stage, we ignore the request and just reply 200
			_, _ = c.Write([]byte("HTTP/1.1 200 OK\r\n\r\n"))
			// connection closes after response
		}(conn)
	}
}
