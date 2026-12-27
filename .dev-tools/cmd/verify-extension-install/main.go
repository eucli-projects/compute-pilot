package main

import (
	"io"
	"os"

	"compute-pilot-devtools/common/toolutil"
)

var spec = toolutil.PlaceholderSpec{
	Name:        "verify-extension-install",
	Title:       "扩展安装、更新与破包拦截",
	WhenNeeded:  "仅支持动态安装或升级插件、工具包的宿主仓库需要",
	WhatToBuild: "按本仓宿主协议就地补齐本地模拟源安装升级闭环、活跃任务防覆盖与坏包/路径穿越拒装实测",
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	return toolutil.RunPlaceholder(spec, args, stdout, stderr)
}
