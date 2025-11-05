# image-compress

一個以 Go 標準函式庫 `image` 打底的簡易圖片壓縮/縮圖 HTTP 服務。

## 特色

- 使用標準 `image`/`image/jpeg`/`image/png`/`image/gif` 套件。
- 以 `golang.org/x/image/draw` 的 `CatmullRom` 進行縮放，畫質較佳。
- 支援輸出格式：`jpeg`、`png`、`gif`（預設 `jpeg`）。
- `jpeg` 可指定 `quality`（1-100，預設 80）。

## 服務端點

- `GET /healthz`：健康檢查，回傳 `ok`。
- `POST /compress`：上傳圖片並壓縮/縮圖。

表單欄位（multipart/form-data）：

- `file`：必填，上傳的圖片檔案（支援 jpeg/png/gif）。
- `maxWidth`：選填，限制輸出寬度（像素）。
- `maxHeight`：選填，限制輸出高度（像素）。
- `quality`：選填，僅 `jpeg` 有效，1-100（預設 80）。
- `format`：選填，`jpeg|png|gif`，預設 `jpeg`。

縮放規則：保持長寬比，將圖片「等比例」縮小至不超過 `maxWidth` / `maxHeight`；若兩者都未提供或原圖已在範圍內，則不縮放（僅重新編碼）。

## 啟動

在專案根目錄執行：

```powershell
# Windows PowerShell / pwsh
$env:ADDR=":8080"  # 可省略，預設 :8080
go run .
```

看到 `image-compress server listening on :8080` 即代表服務啟動。

## 測試上傳（pwsh）

使用 `Invoke-WebRequest`（避免 `curl` 在 pwsh 被別名化）：

```powershell
# 將 input.jpg 換成你的圖片路徑
Invoke-WebRequest -Uri "http://localhost:8080/compress" -Method Post -Form @{
  file=Get-Item "./input.jpg";
  maxWidth='1280';
  maxHeight='1280';
  quality='75';
  format='jpeg'
} -OutFile "./output.jpg"
```

或使用系統安裝的 cURL（若有）：

```powershell
curl.exe -X POST "http://localhost:8080/compress" ^
  -F "file=@input.jpg" ^
  -F "maxWidth=1280" -F "maxHeight=1280" ^
  -F "quality=75" -F "format=jpeg" --output output.jpg
```

## 注意事項
- 目前縮放演算法為 `CatmullRom`（三次濾波），較最近鄰/雙線性更銳利，速度略慢。
- 單檔上傳大小預設限制為 32MB，可在 `main.go` 調整 `maxUploadSize`。
- `png` 與 `gif` 不支援 `quality`，會忽略該參數。

