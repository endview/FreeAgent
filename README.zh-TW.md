<a name="top"></a>

<h1 align="center"><img src="docs/showcase/mark.svg" width="36" alt=""> FreeAgent</h1>

<p align="center"><a href="README.md">简体中文</a> · <a href="README.en.md">English</a> · <strong>繁體中文</strong></p>

<p align="center"><strong>在一個對話裡讀檔案、查資料、寫報告。需要第二份意見時，讓兩位助手並行核對。</strong></p>

<p align="center">
  <a href="https://github.com/endview/FreeAgent/releases/tag/v9.2.0-dev.15"><img src="docs/showcase/preview.svg" alt="FreeAgent v9.2.0-dev.15"></a>
  <a href="https://github.com/endview/FreeAgent/releases"><img src="docs/showcase/platforms.svg" alt="Windows x64, Linux x64"></a>
  <a href="LICENSE"><img src="docs/showcase/license.svg" alt="AGPL-3.0-only"></a>
</p>

<p align="center"><a href="#start">快速上手</a> · <a href="#members">雙人評審</a> · <a href="#cores">多 Core</a> · <a href="#download">下載</a></p>

<p align="center"><img src="docs/showcase/workbench.png" alt="工作台示例：對照兩版效能資料，查看工具呼叫，取回產生的 Markdown 報告。"></p>
<p align="center"><em>工作台示例：對照兩版效能資料，查看工具呼叫，取回產生的 Markdown 報告。</em></p>

<a name="start"></a>

## 第一次使用

從一個預設助手開始。可攜版內建 Web 介面和 PostgreSQL，只需要接入自己的模型。

1. <strong>啟動。</strong>完整解壓後，Windows 雙擊 `FreeAgent.exe`，Linux 用一般使用者執行 `./FreeAgent`。
2. <strong>接入模型。</strong>在對話頁開啟模型設定，填寫服務位址和密鑰，選擇模型後儲存並使用。
3. <strong>試一次檔案任務。</strong>把兩份不含敏感資訊的報告放進 `workspace/`，然後送出：

```text
比較 report-A.md 和 report-B.md，列出變化並引用原句。先讓我預覽，確認後再寫入 review.md。
```

> 初次安裝的內建本機空間預設在寫入前要求確認。使用遠端模型時，任務所需內容可能會傳給服務商。網路搜尋需要模型支援或另設搜尋服務。

<a name="members"></a>

## 一個 Core，兩位評審

受信任的本機入口。每位 Agent 都可以有自己的職責、模型和對話，共用一個 Core 的執行服務。切換助手不用重啟，也不需要再部署一套資料庫。

在預設助手的本機一般對話中開啟「本 Core 成員」，新增兩位成員：程式工程師核對邏輯，測試工程師尋找遺漏的測試條件。手動開啟「多 Agent 協作」後，選擇兩位成員，輸入共同材料。

<p align="center"><img src="docs/showcase/members.png" alt="本 Core 成員 · 介面節選，成員名稱為展示示例。"></p>
<p align="center"><em>本 Core 成員 · 介面節選，成員名稱為展示示例。</em></p>

```text
規則：滿 100 元免運費。
實作：訂單金額大於 100 元時免運費。
已有測試：99 元收運費；101 元免運費。
```

按「確認唯讀分工」。以下是核對方向示例，完成後可選擇彙總結果。

| 成員 | 核對重點 |
| --- | --- |
| 程式工程師 | 恰好 100 元時應當免運費，但目前的實作會收費。 |
| 測試工程師 | 補上金額為 100 元的案例，預期運費為 0。 |

<details>
<summary>也可以直接說出分工</summary>

以圖中簡體中文名稱建立兩位成員並開啟協作後，可在預設助手的本機一般對話中試用以下指令：

```text
让代码工程师查逻辑，让测试工程师看测试
```

自動識別限明確的雙人唯讀句式。涉及檔案時，先為成員設定可讀取的工作區子目錄；留空時停用檔案工具。

</details>

<a name="arch"></a>

## 一個 Core 如何工作

Agent 是負責工作的助手，Core 是共用的執行環境。一個 Core 就能進行雙人評審。需要另一個獨立環境核對自己的資料時，再接入其他 Core。

<p align="center"><img src="docs/showcase/architecture.zh-TW.svg" alt="同一 Core 內按成員授權，跨 Core 時另行確認外發內容。"></p>
<p align="center"><em>同一 Core 內按成員授權，跨 Core 時另行確認外發內容。</em></p>

<details>
<summary>誰能管理另一個 Core？</summary>

在同一台主機上，目標 Core 先授權來源，來源方才能在 Full 權限的本機對話中核對差異、確認切換目標的預設模型。主 Core 只是瀏覽器偏好，不代表額外管理權。

</details>

<a name="cores"></a>

## 與多個 Core 一起工作

討論室適合共同評審。例如把一份效能報告發到房間，點名效能分析師核對資料，再請發布評審判斷風險。

<p align="center"><img src="docs/showcase/discussion.png" alt="多 Core 討論室 · 同一份報告，兩種評審角度"></p>
<p align="center"><em>多 Core 討論室 · 同一份報告，兩種評審角度</em></p>

<strong>點名決定請誰回覆，不是私訊。</strong>房間成員都能看到發言與共享資料。需獨立核對時，從受信任的本機一般對話發起委派，依目標預覽材料，在原對話查看結果。

<details>
<summary>本 Core 討論與跨 Core 委派的區別</summary>

「本 Core 討論」只邀請目前 Core 的成員。未設定預設回覆成員時，未點名只儲存發言，房間回覆不繼承個人檔案工具。跨 Core 委派需另行配對並開啟接單，回執不自動觸發模型。上述成員管理與自然語言委派不向公網或聊天管道開放。

</details>

<a name="download"></a>

## 下載與升級

[Windows x64](https://github.com/endview/FreeAgent/releases/download/v9.2.0-dev.15/FreeAgent-v9.2.0-dev.15-windows-amd64-portable.zip) · [Linux x64](https://github.com/endview/FreeAgent/releases/download/v9.2.0-dev.15/FreeAgent-v9.2.0-dev.15-linux-amd64-portable.tar.gz) · [查看原始碼](https://github.com/endview/FreeAgent/tree/v9.2.0-dev.15) · [發布紀錄](https://github.com/endview/FreeAgent/releases)

可攜包未簽署，下載後請核對發布頁的 `SHA256SUMS.txt`。

<details>
<summary>Linux 啟動與升級注意事項</summary>

```sh
./FreeAgent
```

完整解壓後，在可攜包目錄以一般使用者執行。升級前等待任務結束並核對備份，回退時使用升級前的相容副本。

</details>

<a name="docs"></a>

## 指南與參考

| 主題 | 文件 |
| --- | --- |
| 模型與檔案 | [模型與權限](docs/CONFIGURATION.md) · [附件](docs/ATTACHMENTS.md) · [網路搜尋](docs/WEB_SEARCH.md) |
| 團隊與管道 | [多 Core 與討論室](docs/MULTI_CORE_GUIDE.zh-CN.md) · [訊息管道](docs/CHANNELS.md) |
| 部署與維護 | [伺服器部署](docs/SERVER_DEPLOYMENT.md) · [公網 Web](docs/PUBLIC_WEB.md) · [備份與復原](docs/POSTGRESQL.md) |
| 擴充功能 | [瀏覽器與桌面工具](docs/AUTOMATION_EXTENSIONS.md) · [擴充開發](docs/EXTENSION_DEVELOPMENT_GUIDE.md) |

---

[貢獻指南](CONTRIBUTING.md) · [安全回報](SECURITY.md) · [AGPL-3.0-only](LICENSE) · [第三方聲明](THIRD_PARTY_NOTICES.md) · [回到頂部](#top)
