// tierdesk-route 是 TierDesk 的最小权限路由助手。
//
// 由飞牛生命周期脚本通过 setcap 授予 cap_net_admin 文件能力，仅支持两条固定操作：
//
//	tierdesk-route route show exact <cidr>
//	tierdesk-route route add <cidr> dev <网卡> scope link
//
// 管理器以普通应用用户运行时，需要为 WireGuard 门户客户端网段补回程路由就调用本程序，
// 这样 Web 管理器本身不需要 root / CAP_NET_ADMIN，只把修改路由的能力限制在这个小工具里。
package main

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"os"
	"regexp"
	"syscall"
)

// Linux rtnetlink 相关常量；标准库 syscall 在目标架构（amd64/arm64）上均已提供。
const (
	rtaDst       = 1
	rtaOif       = 4
	rtMsgMinSize = syscall.SizeofRtMsg
)

// 网卡名最长 15 字节（IFNAMSIZ-1），只允许常见字符，避免把奇怪参数传给内核。
var ifacePattern = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,15}$`)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err.Error())
		os.Exit(1)
	}
}

// run 校验命令行参数并执行对应操作；只接受固定两种写法，避免变成通用提权工具。
func run(args []string) error {
	if len(args) == 4 && args[0] == "route" && args[1] == "show" && args[2] == "exact" {
		return showExact(args[3])
	}
	if len(args) == 7 && args[0] == "route" && args[1] == "add" &&
		args[3] == "dev" && args[5] == "scope" && args[6] == "link" {
		return addRoute(args[2], args[4])
	}
	return errors.New("用法：tierdesk-route route show exact <网段> 或 route add <网段> dev <网卡> scope link")
}

// parseIPv4CIDR 解析 IPv4 网段，返回规范化网段与前缀长度。
func parseIPv4CIDR(raw string) (*net.IPNet, int, error) {
	ip, ipnet, err := net.ParseCIDR(raw)
	if err != nil || ip.To4() == nil || ipnet == nil {
		return nil, 0, fmt.Errorf("不是合法的 IPv4 网段：%s", raw)
	}
	ones, bits := ipnet.Mask.Size()
	if bits != 32 || ones < 0 || ones > 32 {
		return nil, 0, fmt.Errorf("IPv4 网段前缀长度不合法：%s", raw)
	}
	return ipnet, ones, nil
}

// rtMsg 是内核 rtnetlink 路由消息头里我们需要的字段（小端序解析）。
type rtMsg struct {
	family uint8
	dstLen uint8
	table  uint8
	typ    uint8
}

func parseRtMsg(b []byte) rtMsg {
	if len(b) < rtMsgMinSize {
		return rtMsg{}
	}
	// RtMsg 布局：Family, Dst_len, Src_len, Tos, Table, Protocol, Scope, Type, Flags(4)
	return rtMsg{
		family: b[0],
		dstLen: b[1],
		table:  b[4],
		typ:    b[7],
	}
}

// showExact 模拟 `ip route show exact <cidr>`（仅主路由表 IPv4）：
// 有路由时输出一行（包含 dev 网卡或表示其他类型路由），没有路由时不输出任何内容。
func showExact(cidrRaw string) error {
	ipnet, ones, err := parseIPv4CIDR(cidrRaw)
	if err != nil {
		return err
	}
	tab, err := syscall.NetlinkRIB(syscall.RTM_GETROUTE, syscall.AF_INET)
	if err != nil {
		return fmt.Errorf("读取路由表失败：%v", err)
	}
	msgs, err := syscall.ParseNetlinkMessage(tab)
	if err != nil {
		return fmt.Errorf("解析路由表失败：%v", err)
	}
	wantDst := ipnet.IP.To4()
	for _, m := range msgs {
		if m.Header.Type != syscall.RTM_NEWROUTE {
			continue
		}
		rt := parseRtMsg(m.Data)
		if rt.family != syscall.AF_INET || rt.table != syscall.RT_TABLE_MAIN || int(rt.dstLen) != ones {
			continue
		}
		attrs, err := syscall.ParseNetlinkRouteAttr(&m)
		if err != nil {
			continue
		}
		var dst []byte
		oif := 0
		for _, a := range attrs {
			switch a.Attr.Type {
			case rtaDst:
				dst = a.Value
			case rtaOif:
				if len(a.Value) >= 4 {
					oif = int(binary.LittleEndian.Uint32(a.Value[:4]))
				}
			}
		}
		if ones > 0 && !bytes.Equal(dst, wantDst) {
			continue
		}
		if rt.typ != syscall.RTN_UNICAST || oif <= 0 {
			// 非单播（如 blackhole）或没有出口网卡：输出非空内容，调用方据此跳过覆盖。
			fmt.Println(ipnet.String())
			return nil
		}
		iface, err := net.InterfaceByIndex(oif)
		if err != nil {
			fmt.Println(ipnet.String())
			return nil
		}
		fmt.Printf("%s dev %s\n", ipnet.String(), iface.Name)
		return nil
	}
	return nil
}

// addRoute 添加一条 scope link 的 IPv4 路由，等价于 `ip route add <cidr> dev <网卡> scope link`。
func addRoute(cidrRaw, ifaceName string) error {
	ipnet, ones, err := parseIPv4CIDR(cidrRaw)
	if err != nil {
		return err
	}
	if !ifacePattern.MatchString(ifaceName) {
		return fmt.Errorf("网卡名不合法：%q", ifaceName)
	}
	iface, err := net.InterfaceByName(ifaceName)
	if err != nil {
		return fmt.Errorf("网卡不存在：%s", ifaceName)
	}
	return netlinkAddRoute(ipnet.IP.To4(), uint8(ones), int32(iface.Index))
}

// netlinkAddRoute 通过 rtnetlink 写入路由并等待内核 ACK。
func netlinkAddRoute(dst []byte, dstLen uint8, oif int32) error {
	fd, err := syscall.Socket(syscall.AF_NETLINK, syscall.SOCK_RAW|syscall.SOCK_CLOEXEC, syscall.NETLINK_ROUTE)
	if err != nil {
		return fmt.Errorf("创建 Netlink 套接字失败：%v", err)
	}
	defer syscall.Close(fd)
	if err := syscall.Bind(fd, &syscall.SockaddrNetlink{Family: syscall.AF_NETLINK}); err != nil {
		return fmt.Errorf("绑定 Netlink 套接字失败：%v", err)
	}
	const seq = uint32(1)
	msg := buildNewRouteMsg(dst, dstLen, oif, seq)
	if err := syscall.Sendto(fd, msg, 0, &syscall.SockaddrNetlink{Family: syscall.AF_NETLINK}); err != nil {
		return fmt.Errorf("发送路由请求失败：%v", err)
	}
	buf := make([]byte, 4096)
	for {
		n, _, err := syscall.Recvfrom(fd, buf, 0)
		if err != nil {
			return fmt.Errorf("接收内核应答失败：%v", err)
		}
		msgs, err := syscall.ParseNetlinkMessage(buf[:n])
		if err != nil {
			return fmt.Errorf("解析内核应答失败：%v", err)
		}
		for _, m := range msgs {
			if m.Header.Seq != seq {
				continue
			}
			switch m.Header.Type {
			case syscall.NLMSG_ERROR:
				if len(m.Data) < 4 {
					return errors.New("内核错误应答格式不正确")
				}
				code := int32(binary.LittleEndian.Uint32(m.Data[:4]))
				if code == 0 {
					return nil
				}
				return netlinkErrno(syscall.Errno(-code))
			case syscall.NLMSG_DONE:
				return nil
			}
		}
	}
}

// buildNewRouteMsg 组装 RTM_NEWROUTE 请求：主路由表、boot 协议、scope link、单播路由。
func buildNewRouteMsg(dst []byte, dstLen uint8, oif int32, seq uint32) []byte {
	const (
		attrValueLen = 4
		attrTotalLen = syscall.SizeofRtAttr + attrValueLen
	)
	total := syscall.SizeofNlMsghdr + syscall.SizeofRtMsg + 2*attrTotalLen
	b := make([]byte, total)
	// NlMsghdr
	binary.LittleEndian.PutUint32(b[0:4], uint32(total))
	binary.LittleEndian.PutUint16(b[4:6], syscall.RTM_NEWROUTE)
	binary.LittleEndian.PutUint16(b[6:8], syscall.NLM_F_REQUEST|syscall.NLM_F_ACK|syscall.NLM_F_CREATE|syscall.NLM_F_EXCL)
	binary.LittleEndian.PutUint32(b[8:12], seq)
	binary.LittleEndian.PutUint32(b[12:16], 0)
	// RtMsg
	off := syscall.SizeofNlMsghdr
	b[off+0] = syscall.AF_INET
	b[off+1] = dstLen
	b[off+4] = syscall.RT_TABLE_MAIN
	b[off+5] = syscall.RTPROT_BOOT
	b[off+6] = syscall.RT_SCOPE_LINK
	b[off+7] = syscall.RTN_UNICAST
	off += syscall.SizeofRtMsg
	// RTA_DST
	binary.LittleEndian.PutUint16(b[off:off+2], uint16(attrTotalLen))
	binary.LittleEndian.PutUint16(b[off+2:off+4], rtaDst)
	copy(b[off+4:off+8], dst)
	off += attrTotalLen
	// RTA_OIF
	binary.LittleEndian.PutUint16(b[off:off+2], uint16(attrTotalLen))
	binary.LittleEndian.PutUint16(b[off+2:off+4], rtaOif)
	binary.LittleEndian.PutUint32(b[off+4:off+8], uint32(oif))
	return b
}

// netlinkErrno 把内核 errno 转成可读的中文错误提示。
func netlinkErrno(errno syscall.Errno) error {
	switch errno {
	case syscall.EPERM, syscall.EACCES:
		return fmt.Errorf("权限不足（%v）：请确认已为 tierdesk-route 设置 cap_net_admin 文件能力", errno)
	case syscall.EEXIST:
		return fmt.Errorf("路由已存在（%v）", errno)
	case syscall.ENODEV:
		return fmt.Errorf("网卡不存在或已失效（%v）", errno)
	default:
		return fmt.Errorf("内核返回错误：%v", errno)
	}
}
