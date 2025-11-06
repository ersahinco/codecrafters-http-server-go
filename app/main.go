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

	// 1️⃣ Read the request line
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

	// 2️⃣ Read headers, extract User-Agent if present
	var userAgent string
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			break
		}
		line = strings.TrimRight(line, "\r\n")
		if line == "" {
			break // blank line → end of headers
		}

		if strings.HasPrefix(strings.ToLower(line), "user-agent:") {
			userAgent = strings.TrimSpace(strings.TrimPrefix(line, "User-Agent:"))
			fmt.Println("🧠 User-Agent found:", userAgent)
		}
	}

	// 3️⃣ Decide response based on path
	var response string

	switch {
	case strings.HasPrefix(path, "/echo/"):
		body := strings.TrimPrefix(path, "/echo/")
		response = fmt.Sprintf(
			"HTTP/1.1 200 OK\r\nContent-Type: text/plain\r\nContent-Length: %d\r\n\r\n%s",
			len(body), body,
		)

	case path == "/user-agent":
		body := userAgent
		response = fmt.Sprintf(
			"HTTP/1.1 200 OK\r\nContent-Type: text/plain\r\nContent-Length: %d\r\n\r\n%s",
			len(body), body,
		)

	case path == "/":
		response = "HTTP/1.1 200 OK\r\n\r\n"

	default:
		response = "HTTP/1.1 404 Not Found\r\n\r\n"
	}

	// 4️⃣ Send response
	conn.Write([]byte(response))
	fmt.Println("📤 Sent response for path:", path)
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
