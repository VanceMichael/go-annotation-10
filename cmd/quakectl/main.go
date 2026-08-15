// Command quakectl 是地震应急响应与救援力量调度平台的命令行入口。
package main

import (
	"os"

	"quakeops/internal/cli"
)

func main() {
	os.Exit(cli.Run(os.Args[1:], os.Stdout, os.Stderr))
}
