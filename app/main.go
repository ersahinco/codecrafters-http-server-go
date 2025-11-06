package main

import (
	"bufio"
	"fmt"
	"net"
	"os"
	"strings"
)

func handleConnection(conn net.Conn) {
	defer conn.Close()

	reader := bufio.NewReader(conn)

	// Read the request line (first line)
	requestLine, err := reader.ReadString('\n')
	if err != nil {
		return
	}
	requestLine = strings.TrimSpace(requestLine)
	fmt.Println("📥 Request line:", requestLine)

	// Split "GET /path HTTP/1.1"
	parts := strings.Split(requestLine, " ")
	if len(parts) < 3 {
		return
	}
	path := parts[1]
	fmt.Println("➡️ Path:", path)

	// Skip headers (until a blank line)
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			break
		}
		if line == "\r\n" {
			break // end of headers
		}
	}

	// Respond depending on path
	var response string
	if path == "/" {
		response = "HTTP/1.1 200 OK\r\n\r\n"
	} else {
		response = "HTTP/1.1 404 Not Found\r\n\r\n"
	}

	conn.Write([]byte(response))
	fmt.Println("📤 Sent:", strings.TrimSpace(response))
}

func main() {
	fmt.Println("🚀 Server running on :4221")

	l, err := net.Listen("tcp", "0.0.0.0:4221")
	if err != nil {
		fmt.Println("Failed to bind:", err)
		os.Exit(1)
	}
	defer l.Close()

	for {
		conn, err := l.Accept()
		if err != nil {
			continue
		}
		go handleConnection(conn)
	}
}
