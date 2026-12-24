# Neon Agent Light

[English](README.md) | 繁體中文

![展示](docs/demo.gif)

Windows 置頂小紅綠燈,同時顯示 herdr 裡的 agent 與 Claude / Gemini / Muse 桌面版的狀態。

| 燈 | 意思 |
|---|---|
| 紅燈閃 | 有 agent 等你授權或回答 |
| 黃燈呼吸 | 有 agent 工作中 |
| 綠燈 | 全部完成或閒置 |

總燈號取最緊急的:紅 > 黃 > 綠。每列名稱前的小燈是各自的狀態:紅=等你、黃=工作中、綠=完成、灰紫=閒置、空心=未開啟或不明。

視窗永遠在最上層,平常半透明(預設 70%),滑鼠移上去或有 agent 等你時變成不透明。拖曳移動、右鍵開選單。

平常只顯示紅綠燈,滑鼠移上去展開詳細畫面,離開就收起。燈放在螢幕右半邊會往左展開,放左半邊往右展開,不會跨到隔壁螢幕。雙擊或右鍵「固定展開」可以一直開著。紅綠燈換顏色時,邊框會照拍子閃 4 秒。Windows 關閉動畫效果時,會直接切換不播動畫,邊框只加亮不閃。滑鼠穿透開啟後點不到它、也不會展開,按 Ctrl+Alt+L 或從系統匣圖示的右鍵選單關閉。

滑鼠移上去,右上角會出現最小化鈕,按下就縮到系統匣。圖示顏色跟著總燈號,紅燈會閃;左鍵點圖示叫回視窗,右鍵開選單。

## 剩餘額度

顯示「5 小時」和「每週」中剩比較少的那個。低於 40% 變黃,低於 20% 變紅。超過 1 小時沒更新會變暗。

- codex:透過 `codex app-server` 查詢,不用設定。工作中每分鐘、剛做完立刻、閒置時每 5 分鐘更新。
- code:右鍵選「讀取 code 額度」,會在 Claude Code 原本的狀態列指令前接上 `statusline-tap.exe`。沒有狀態列時,會加一個只記額度、不顯示內容的指令,外掛(mod)畫的狀態列不受影響。Claude 桌面版顯示同一組數字(假設同帳號)。
- agy:右鍵選「讀取 agy 額度」,同樣使用狀態列機制,不輪詢 Google 的服務。只看 Gemini 模型的額度。
- Gemini、Muse 桌面版:沒有可讀的介面,顯示「—」。

顯示「未接」表示還沒做這一步。右鍵選「額度明細」可以看每個時段的剩餘、已用、重置與資料時間。

接上前會把設定檔備份成 `settings.json.agentlight-backup`,再點一次選單就能還原。只儲存百分比與重置時間,不讀登入憑證。

## 音效

| 時機 | 聲音 |
|---|---|
| 等你處理 | 響一次;2 分鐘後還沒處理,小聲再提醒一次 |
| 做完一個 | 短音 |
| 兩個以上一起跑,全部做完 | 完整版 |

不到 15 秒的工作不出聲(設定檔 `sound_min_seconds` 可改),3 秒內連續做完只響一次。沒響的原因可以在「匯出偵測資訊」的音效紀錄查到。右鍵可選 11 種音效、調音量或靜音,選的時候會試聽。音效由 `tools/sounds` 合成,沒有使用取樣素材。

## 需求與限制

- Windows 10 / 11(64 位元)。
- 終端機裡的 agent 要跑在 [herdr](https://herdr.dev) 裡才會顯示。
- 桌面版靠按鈕文字判斷,內建中文與英文;其他語言要在設定檔加規則。
- 介面目前只有繁體中文。

## 狀態來源

- herdr:每 2 秒執行 `herdr agent list` 與 `herdr workspace list`,只讀不寫。
- 桌面版:每 2 秒用 Windows UI Automation 讀視窗上的按鈕名稱。有「停止」鈕是工作中,同時有「允許」和「拒絕」是等你處理。不讀輸入內容、不點擊、不連網。視窗縮到系統匣時讀不到,顯示「未開啟」。

## 設定檔

`%APPDATA%\AgentLight\config.json`,改完要重開程式。

- `herdr_machines`:`""` 是本機。要看 herdr 存的 SSH 主機就加名稱,例如 `["", "my-server"]`。每次查詢都會連一次 SSH,預設 15 秒一次。
- `herdr_path`:找不到 herdr.exe 時填完整路徑。
- `desktop_apps`:每個程式的執行檔名稱與按鈕規則(正規表示式,不分大小寫)。

## 校正桌面版

在桌面版正在回答時,右鍵選「匯出偵測資訊」,會列出所有按鈕名稱。按鈕名稱可能含對話標題,分享前先看過。

## 安裝

1. 到 [Releases](../../releases/latest) 下載 zip,解壓縮到固定的資料夾。
2. 執行 `AgentLight.exe`。`statusline-tap.exe` 要放在同一個資料夾。

執行檔沒有數位簽章,Windows SmartScreen 可能會跳警告。它是由 GitHub Actions 從這裡的原始碼直接編譯的,也可以自己編譯:

    go mod tidy
    go build -trimpath -ldflags "-H=windowsgui -s -w" -o AgentLight.exe .
    go build -trimpath -ldflags "-s -w" -o statusline-tap.exe ./statusline-tap

## 閃爍提醒

紅綠燈換色時邊框會閃 4 秒,每秒不超過 3 次。對光敏感的人請在 Windows 設定關閉「動畫效果」,邊框就只加亮不閃。

## 授權

程式碼採 MIT。字型 Chakra Petch 採 SIL Open Font License 1.1,見 `assets/OFL.txt`。音效由 `tools/sounds` 合成。

這是非官方工具,與 Anthropic、OpenAI、Google、Meta、herdr 沒有關係。
