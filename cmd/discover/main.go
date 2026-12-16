package main

import (
	"encoding/json"
	"log"
	"loongson.cn/k8s-loonggpu-dra-driver/pkg/loonggpu"
	"os"
)

func main() {
	inv, err := loonggpu.Host().Discover()
	if err != nil {
		log.Fatal(err)
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	if err := enc.Encode(inv); err != nil {
		log.Fatal(err)
	}
}
