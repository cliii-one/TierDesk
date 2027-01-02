// Package tray 提供 Windows 系统托盘图标（其他平台为空实现）。
// 托盘菜单提供「打开 TierDesk」与「退出」，左键/双击托盘图标同样触发打开。
// 点击窗口右上角关闭按钮时窗口会隐藏到托盘，只有托盘菜单的「退出」才真正结束程序。
package tray

// Options 托盘运行参数。
type Options struct {
	// OnOpen 点击托盘图标或「打开 TierDesk」菜单时回调（由主程序打开/聚焦窗口）。
	OnOpen func()
	// OnQuit 用户选择「退出」后回调，通知主程序开始优雅退出。
	OnQuit func()
}
