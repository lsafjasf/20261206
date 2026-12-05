package main

import (
	"fmt"
	"net/http"
	"os"

	"regressionselector/internal/app"
	"regressionselector/internal/httpapi"
)

func main() {
	application, err := app.Load()
	if err != nil {
		fmt.Fprintln(os.Stderr, "初始化失败:", err)
		os.Exit(1)
	}

	command := "demo"
	if len(os.Args) > 1 {
		command = os.Args[1]
	}

	switch command {
	case "demo":
		if err := runDemo(application); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
	case "serve":
		addr := ":8080"
		if len(os.Args) > 2 {
			addr = os.Args[2]
		}
		server := httpapi.New(application)
		fmt.Println("回归子集选择服务监听", addr)
		if err := http.ListenAndServe(addr, server.Handler()); err != nil {
			fmt.Fprintln(os.Stderr, "服务退出:", err)
			os.Exit(1)
		}
	default:
		fmt.Fprintln(os.Stderr, "未知命令，可用: demo | serve")
		os.Exit(2)
	}
}
