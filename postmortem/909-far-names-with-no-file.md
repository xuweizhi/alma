# Postmortem: 另一台电脑的回复里，不存在的文件名也成了链接

## 事故概述

| 属性 | 值 |
|------|-----|
| **事故 ID** | PM-909 |
| **严重级别** | P2 - 中（点了只会报错；同一条回复里的下载链接不能点） |
| **影响范围** | 桌面端查看另一台电脑（已配对的电脑，或 hc 网络中的机器）上的智能体聊天；问题 2 也影响本机聊天 |
| **发现时间** | 2027-01-02 |
| **相关** | PM-904（远程卡片 404） |

## 事故描述

智能体在回复里写了 `` `IchorCast-0.42.1-arm64.dmg` ``，桌面端把它变成了文件链接。点击后只有一句
`Couldn't get "IchorCast-0.42.1-arm64.dmg" from hq: alma api 404: File not found`。
那个文件其实在智能体自己的临时目录里，不在聊天目录，桌面端却按“聊天目录 + 文件名”去取。

同一条回复里还有 GitHub 的下载链接，写作 ``[`IchorCast-0.42.1-arm64.dmg`](https://github.com/…)``，
本来可以点开下载，却显示成了一串带方括号的普通文字。

## 根因分析

### 问题 1：另一台电脑的文件名只看样子，不问在不在

**文件**: `desktop-native/internal/app/hdc_filelinks.go`

本机聊天里，文件真的存在才会变成链接（`hdcReplyLinkedIn`）。另一台电脑的文件在本机磁盘上查不到，所以
`hdcRemoteReplyLinked` 只要名字像文件就做成链接，从不问那台电脑。卡片（`hdcReplyFilesFar`）和输出面板
（`out_there.go`）早就会问，只有正文里的链接没有。

### 问题 2：链接文字里的代码又被做成一层链接

两个链接函数都用 `` `([^`\n]+)` `` 替换整行的代码片段，包括已经在 Markdown 链接文字里的那些：

```go
// 问题代码
lines[i] = hdcInlineCodeRe.ReplaceAllStringFunc(lines[i], func(span string) string {
```

``[`x.dmg`](https://…)`` 变成 ``[[`x.dmg`](<alma-file:x.dmg>)](https://…)``。Markdown 不允许链接套链接，
里层生效，外层的网址就成了普通文字。本机聊天里文件存在时同样会出错。

## 修复方案

1. `hdc_farlinks.go` 的 `hdcFarReplyLinked`：回复写完后，用输出面板已有的那套查询（`out_there.go`，同一份缓存、
   同一套重试间隔）问那台电脑。只有对方明确回答 `File not found` 的名字才恢复成普通代码文字。还没回答、连不上、
   是文件夹、或对方版本太旧没有这个接口时，链接照旧。文件后来写出来了，名字会重新变成链接。
2. `hdcReplaceCode`：代码片段在 Markdown 链接的文字里时原样保留，本机和远程共用。

## 经验教训

- 同一件事（“那台电脑有没有这个文件”）已经有两处在问，第三处却靠猜。加新的远程功能时，先找已有的查询再动手。
- “不知道”和“没有”要分开：只有明确的“没有”才能拿掉用户能点的东西。
- 用正则改写 Markdown 时，要先跳过已经是链接的部分。

## 测试

- `TestHdcFarNamesWithNoFile`：不存在的名字是普通文字，存在的是链接；文件后来出现就变成链接；对方没有这个接口时保持原样。
- `TestHdcLinkWithCodeInItIsOneLink`：链接文字里的代码不再套一层链接，本机和远程各测一遍。
