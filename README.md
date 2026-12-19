# aquoplay

DTCP-IP 対応レコーダーに保存された録画を、ターミナル UI から選んで
mpv / ffplay でストリーミング再生する Go 製ツールです。
DLNA 発見・ブラウズは goupnp、DTCP 復号は libdtcpip を使用します。
Python ランタイムは不要です。

## 必要条件

- `mpv` (推奨) または `ffplay`
- DTCP-IP デバイス認証情報 `credentials.env`
- Go 1.27 以上 (ビルドする場合)

## セットアップ

### 1. プレイヤー

mpv (推奨):

```bash
# Debian/Ubuntu
sudo apt install mpv
```

ffplay を使う場合は FFmpeg に含まれます。

### 2. credentials.env の配置

DTCP-IP デバイス認証情報 (`credentials.env`) を
`~/.local/share/pydtcpip/credentials.env` に配置してください。
(libdtcpip の DeviceStore がこのパスを読み込みます。)

### 3. ビルド

```bash
git clone https://github.com/Thlon157-YuiChan/AquoPlay.git
cd AQuoPlay
go build -o aquoplay .
cp aquoplay ~/.local/bin/
```

リリース版バイナリは GitHub Releases から取得できます。

## 使い方

```bash
# レコーダーを自動探索
aquoplay

# サーバ URL を直接指定
aquoplay --server http://<recorder-ip>:<port>/

# 録画一覧だけ表示
aquoplay --list
aquoplay --list --server http://<recorder-ip>:<port>/

# フォルダ構造を表示
aquoplay --folders
```

## キー操作

| キー | 動作 |
|------|------|
| ↑ / ↓ / PgUp / PgDn | 移動 |
| P / Enter | フォルダを開く / 録画を再生 |
| Backspace | 親フォルダに戻る |
| r | 録画一覧を再読込 |
| Esc | レコーダー選択に戻る (複数台時) |
| q / Ctrl+C | 終了 |

再生中は mpv/ffplay のウィンドウで操作します。

## E/F プレフィックス

録画一覧の各行には E または F のプレフィックスが付きます。

- **E**: DTCP 暗号化された録画 (libdtcpip で復号)
- **F**: 平文 (非暗号化) の録画 (直接 HTTP ストリーミング)
- **L**: ライブ/放送録画

## トラブルシュート

- **レコーダーが見つからない**: `--server` で URL を直接指定してください。
- **credentials が無い**: `~/.local/share/pydtcpip/credentials.env` の存在を確認してください。
- **再生が開始されない**: mpv/ffplay がインストールされているか確認してください。

## ライブラリとして利用

`recorder` パッケージは `libaquo` モジュールに分離されています。

```go
import "github.com/Thlon157-YuiChan/libaquo"

servers, _ := libaquo.Discover(ctx, 5)
res, _ := libaquo.Browse(ctx, servers[0].URL)
for _, rec := range res.Recordings {
    fmt.Println(rec.Title)
}
```

ストリーミングは `libaquo.StartStream` を使用します。

## ライセンス

MIT

## 使用ライブラリ

- [libdtcpip](https://github.com/Thlon157-YuiChan/libdtcpip) — DTCP-IP プロトコル実装
- [libaquo](https://github.com/Thlon157-YuiChan/libaquo) — DLNA ブラウズ/ストリーミングラッパー
- [goupnp](https://github.com/huin/goupnp) — DLNA/UPnP 発見・ブラウズ

## 謝辞

- [pydtcpip](https://pypi.org/project/pydtcpip/) — DTCP-IP / DLNA プロトコル実装（オリジナル）
- [@markun_Dh](https://x.com/markun_Dh) — DTCP-IP 鍵についての研究