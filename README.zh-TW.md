<h1 align="center">FreeAgent</h1>

<p align="center"><a href="README.md">简体中文</a> · <a href="README.en.md">English</a> · <strong>繁體中文</strong></p>

<p align="center"><strong>本機 AI 工作台。讓助手讀取檔案、查資料、寫報告，寫入前由你確認。</strong></p>

<p align="center">
  <a href="https://github.com/endview/FreeAgent/releases/tag/v9.1.0-dev.10"><img src="docs/showcase/preview.svg" alt="Preview v9.1.0-dev.10"></a>
  <a href="https://github.com/endview/FreeAgent/releases"><img src="docs/showcase/platforms.svg" alt="Windows x64, Linux x64"></a>
  <a href="LICENSE"><img src="docs/showcase/license.svg" alt="AGPL-3.0-only"></a>
</p>

<p align="center">
  <a href="https://github.com/endview/FreeAgent/releases/download/v9.1.0-dev.10/FreeAgent-v9.1.0-dev.10-windows-amd64-portable.zip">Windows x64</a> ·
  <a href="https://github.com/endview/FreeAgent/releases/download/v9.1.0-dev.10/FreeAgent-v9.1.0-dev.10-linux-amd64-portable.tar.gz">Linux x64</a> ·
  <a href="https://github.com/endview/FreeAgent/tree/v9.1.0-dev.10" title="預覽版原始碼">源碼</a> ·
  <a href="docs/README.md">指南</a>
</p>

![FreeAgent 工作台：比較兩版行動端效能，右側可查看工具呼叫、耗時與上下文用量](docs/showcase/workbench.png)

*範例資料：助手比較兩版效能報告，產生 Markdown 檔案。右側可以核對它讀了什麼、做了什麼。*

## 第一次使用

可攜版內含網頁介面和 PostgreSQL，不必安裝 Go、Node.js 或資料庫。**模型需自行設定**，先用一個 Core 即可，不必設定訊息管道或協作服務。

1. **啟動。** Windows 完整解壓縮後按兩下 `FreeAgent.exe`。Linux 請以一般使用者身分執行下方指令，開啟終端機顯示的本機網址。網址內含存取憑證，請勿分享。
2. **選擇模型。** 在對話頁選擇設定模型，填入服務網址及金鑰，測試連線後選擇模型，或手動輸入模型 ID。儲存並啟用模型。
3. **試做檔案任務。** 在可攜版的 `workspace/` 目錄放一份不含敏感資訊的 `notes.md`，然後送出：

> 閱讀 notes.md，分別列出已決定的事項和待解決的問題，並附上對應原文。先讓我預覽，確認後再寫入 review.md。

初次啟動時，內建的本機空間預設可讀取工作區，寫入前需確認（`Ask`）。自行新增的空間預設關閉工具（`None`）。使用遠端模型時，任務所需內容可能會傳送給模型服務商。

<details>
<summary>Linux 啟動指令與升級注意事項</summary>

```sh
tar -xzf FreeAgent-v9.1.0-dev.10-linux-amd64-portable.tar.gz
cd FreeAgent-v9.1.0-dev.10-linux-amd64-portable
./FreeAgent
```

這是未簽署的開發預覽版。請比對[發布頁](https://github.com/endview/FreeAgent/releases/tag/v9.1.0-dev.10)上的 `SHA256SUMS.txt`。升級前先備份，解壓縮到新目錄，沿用原資料目錄並一起更新 Core 與管道程式。預設分支的原始碼可能與預覽版不同。

</details>

## 與多個 Core 一起工作

同一份報告，可以請一個 Core 核對數字，另一個評估上線風險。在討論室選取成員、附上資料，再決定是否允許本次查閱。**點名決定邀請誰回覆，房間成員都能看到訊息和分享的資料。** 未點名時只記錄訊息。

![討論室範例：效能分析師與發布審查者分別提出結論](docs/showcase/discussion.png)

只想請指定的 Core 核對它本機的檔案？從符合條件的本機對話發起委派，預覽要傳送的資料再確認，結果會回到原對話。[多 Core 使用指南](docs/MULTI_CORE_GUIDE.zh-CN.md)

<details>
<summary>FreeAgent 和 OpenClaw 怎麼選？</summary>

想在同一個工作台查看工具呼叫、核對檔案改動，或邀請兩個 Core 評閱同一份報告，可以先試 FreeAgent。若主要想在 WhatsApp、Discord 或 Slack 使用助手，先看 [OpenClaw 的頻道指南](https://docs.openclaw.ai/channels)。FreeAgent 的[管道指南](docs/CHANNELS.md)介紹 Telegram、飛書和 QQ 的接入方式。

</details>

## 依用途查閱文件

| 想做什麼 | 從這裡開始 |
| --- | --- |
| 設定模型與網路搜尋 | [模型與權限](docs/CONFIGURATION.md) · [搜尋服務](docs/WEB_SEARCH.md) |
| 查看附件、記憶與長對話 | [附件](docs/ATTACHMENTS.md) · [記憶](docs/MEMORY.md) · [上下文](docs/CONTEXT_MANAGEMENT.md) |
| 在伺服器或聊天平台使用 | [伺服器部署](docs/SERVER_DEPLOYMENT.md) · [公開網頁](docs/PUBLIC_WEB.md) · [Telegram、飛書與 QQ](docs/CHANNELS.md) |
| 新增工具與擴充功能 | [瀏覽器與桌面操作](docs/AUTOMATION_EXTENSIONS.md) · [擴充開發](docs/EXTENSION_DEVELOPMENT_GUIDE.md) · [範例](examples/README.md) |
| 備份、疑難排解與還原 | [PostgreSQL](docs/POSTGRESQL.md) · [診斷與更新](docs/DIAGNOSIS_AND_UPDATES.md) · [還原](docs/RECOVERY.md) |

<details>
<summary>在命令列繼續已有的對話</summary>

在 Windows 可攜版目錄中執行。第二行的範例 ID 請換成第一行列出的對話 ID。

```powershell
.\bin\freeagent.exe sessions --data-dir .\data\Harness-pg-v1
.\bin\freeagent.exe chat --data-dir .\data\Harness-pg-v1 --resume '<對話ID>'
```

</details>

[貢獻指南](CONTRIBUTING.md) · [安全回報](SECURITY.md) · [AGPL-3.0-only](LICENSE) · [第三方聲明](THIRD_PARTY_NOTICES.md) · [歷次發布](https://github.com/endview/FreeAgent/releases) · [舊版完整說明](https://github.com/endview/FreeAgent/blob/v9.1.0-dev.8/README.zh-TW.md)
