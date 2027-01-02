# Postmortem 901: 另一台电脑的 agent 在回复里提到的文件，卡片点开报 HTTP 404

## 现象

桌面端看另一台电脑上的 herdr 会话。回复里写到一个文件（例如 `CHANGELOG.md`），下面出现它的
卡片，第一页的预览和大小都对；点开却提示 `Couldn't get "CHANGELOG.md" from hq: HTTP 404`，
「在 Finder 中显示」也一样。文件就在那台电脑上，没有问题。

## 根因

卡片有两种来源，画的是同一张卡（`hdc_filecards.go` 的 `hdcReplyFile`）：

| 来源 | 预览 | 打开（旧） |
| --- | --- | --- |
| `alma send` 发来的 | `/api/files-abs-face` | `/api/herdr/sent`，200 |
| 回复的文字里提到的 | `/api/files-abs-face` | `/api/herdr/sent`，**404** |

`/api/herdr/sent` 只交出这个 pane 的记录里 `alma send` 发过的文件（`server-go/internal/herdr/sent.go`），
这是它的规则，没有错。

- `44d3b089a2`（2026-12-28）让远端卡片都从这个接口取文件。当时远端会话里只有发来的文件有卡片，
  所以没问题。
- `472fa8f512`（2026-12-31）让回复里提到的文件在远端会话里也有卡片，复用了同一张卡，
  打开的路却没有跟着变。

预览走的是另一条路，所以卡片看上去一切正常，只有点了才知道。

## 修复

打开和显示都走会话所在电脑自己的文件接口（`sideOpenPath` / `sideReveal`，和正文里的文件链接
同一条路），不分文件是发来的还是提到的。`hdcSentOpen` / `hdcSentDownload` 这份单独的下载删掉：
共用的那份还能断点续传，也没有 512 MB 的上限。聊天里直接画出来的图片和视频都是发来的，
仍用 `/api/herdr/sent`。

iOS 和 Android 查过：提到的文件一直用 `/api/files-abs-binary`，没有这个问题。

## 教训

- 一个接口只认一部分文件时，复用它的组件要先问：新来的文件也在这一部分里吗？
- 卡片能画出来不代表能打开。预览和打开走不同的接口时，测试要真的点一下。
- 同一件事（把远端文件取到本机再打开）不要有两份实现。

## 测试

`hd_far_test.go` 的 `TestHdFarFileCardOpens`：配对的电脑和 mesh 里的机器，各点一张提到的和一张
发来的文件卡片，检查打开的本机副本内容正确。测试用的服务器对没发过的文件在 `/api/herdr/sent`
回 404，和真的一样；换回旧代码，提到的那张报出同一句 `HTTP 404`。
