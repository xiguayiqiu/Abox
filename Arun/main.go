// Package main 是 arun：给 ABox 容器用的极简服务管理器。
//
// 分工要说清：abox 只负责「实例就绪后把程序带起来一次」和「停止时收干净」，
// 常驻监督（崩溃再拉起、启停、状态、日志）全在这里。ABox 里刻意不做第二套
// 期望态——多一个监督器就多一处要 debug 的地方。
//
// 定义采用 runit 风格的目录约定（/etc/arun.d/<名字>/run），因为服务定义要能
// 跟着 rootfs 打包迁移、能手写也能 `arun add` 生成，与 /etc/abox.init.d 同一套哲学。
package main

import (
	"fmt"
	"os"
)

// VERSION 是 arun 自己的版本线，与 abox 同号但独立演进：
// App 装进容器时会把它写进 <rootfs>/usr/local/bin/arun.version，用于判断要不要补装。
// 0.2.0 起加入 systemd 模式（默认），runit 模式完整保留；
// 0.2.1 修复 backoff 文案缺失（i18n）与 - 前缀/模板实例化等 systemd 单元解析问题；
// 0.3   支持新服务的动态发现与 socket 按需拉起（runit + systemd）。
const VERSION = "0.3"

func main() {
	if err := dispatch(os.Args[1:]); err != nil {
		fmt.Fprintf(os.Stderr, "arun: %v\n", err)
		os.Exit(1)
	}
}
