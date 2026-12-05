package main

import (
	"flag"
	"log"
	"net/http"
)

func main() {
	addr := flag.String("addr", "127.0.0.1:8080", "监听地址")
	dir := flag.String("data", "data", "JSON 数据目录")
	mock := flag.Bool("mock", false, "启动前写入本地冲突样例")
	flag.Parse()

	store, err := OpenStore(*dir)
	if err != nil {
		log.Fatalf("打开数据目录失败: %v", err)
	}
	if *mock {
		if err := SeedMock(store); err != nil {
			log.Fatalf("写入 mock 样例失败: %v", err)
		}
	}
	log.Printf("监听 %s，数据目录 %s，当前合并纪元 %d", *addr, *dir, store.Epoch())
	log.Fatal(http.ListenAndServe(*addr, NewServer(store)))
}
