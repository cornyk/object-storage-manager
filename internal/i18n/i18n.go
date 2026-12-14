// Package i18n translates backend messages (errors, dialog titles, …).
// UI strings live in frontend/i18n.js; both sides use the same language codes.
package i18n

import (
	"fmt"
	"strings"
	"sync/atomic"
)

// Supported languages.
const (
	ZhCN = "zh-CN"
	ZhTW = "zh-TW"
	En   = "en"
)

// Languages lists the supported languages.
var Languages = []string{ZhCN, ZhTW, En}

var current atomic.Value

func init() { current.Store(ZhCN) }

// Normalize maps a system or user language tag to a supported language.
// Traditional Chinese regions map to zh-TW, other Chinese to zh-CN, the rest to en.
func Normalize(lang string) string {
	l := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(lang), "_", "-"))
	switch {
	case l == "":
		return ""
	case strings.HasPrefix(l, "zh-tw"), strings.HasPrefix(l, "zh-hk"), strings.HasPrefix(l, "zh-mo"), strings.HasPrefix(l, "zh-hant"):
		return ZhTW
	case strings.HasPrefix(l, "zh"):
		return ZhCN
	default:
		return En
	}
}

// Set switches the current language. Empty input is ignored.
func Set(lang string) {
	if n := Normalize(lang); n != "" {
		current.Store(n)
	}
}

// Current returns the current language.
func Current() string { return current.Load().(string) }

// T returns the message for key in the current language, formatted with args.
// It falls back to Simplified Chinese and then to the key itself.
func T(key string, args ...any) string {
	m, ok := messages[key]
	if !ok {
		return key
	}
	s := m[Current()]
	if s == "" {
		s = m[ZhCN]
	}
	if len(args) > 0 {
		return fmt.Sprintf(s, args...)
	}
	return s
}

// Errorf returns a translated error. The last error argument, if any, is
// wrapped so errors.Is / errors.As keep working.
func Errorf(key string, args ...any) error {
	msg := T(key, args...)
	for i := len(args) - 1; i >= 0; i-- {
		if err, ok := args[i].(error); ok {
			return &wrapped{msg: msg, err: err}
		}
	}
	return &wrapped{msg: msg}
}

type wrapped struct {
	msg string
	err error
}

func (w *wrapped) Error() string { return w.msg }
func (w *wrapped) Unwrap() error { return w.err }

type msg = map[string]string

var messages = map[string]msg{
	// Config
	"cfg.parse":          {ZhCN: "配置文件格式错误: %v", ZhTW: "設定檔格式錯誤: %v", En: "Invalid config file: %v"},
	"cfg.unknownfield":   {ZhCN: "第 %s 行：未知字段 %s", ZhTW: "第 %s 行：未知欄位 %s", En: "line %s: unknown field %s"},
	"cfg.nth":            {ZhCN: "第 %d 个连接", ZhTW: "第 %d 個連線", En: "connection #%d"},
	"cfg.dup":            {ZhCN: "连接名称重复: %s", ZhTW: "連線名稱重複: %s", En: "Duplicate connection name: %s"},
	"cfg.notfound":       {ZhCN: "连接不存在: %s", ZhTW: "連線不存在: %s", En: "Connection not found: %s"},
	"cfg.noname":         {ZhCN: "缺少 name", ZhTW: "缺少 name", En: "missing name"},
	"cfg.nobucket":       {ZhCN: "缺少 bucket", ZhTW: "缺少 bucket", En: "missing bucket"},
	"cfg.badbucket":      {ZhCN: "bucket 名称不能包含 / 或空格: %q", ZhTW: "bucket 名稱不可包含 / 或空格: %q", En: "bucket name must not contain / or spaces: %q"},
	"cfg.badprefix":      {ZhCN: "起始目录不合法: %q", ZhTW: "起始資料夾不合法: %q", En: "invalid start folder: %q"},
	"cfg.bucketsrenamed": {ZhCN: "（已改为 bucket：每个连接对应一个 bucket，例如 bucket: my-bucket）", ZhTW: "（已改為 bucket：每個連線對應一個 bucket，例如 bucket: my-bucket）", En: " (now bucket: each connection opens one bucket, e.g. bucket: my-bucket)"},
	"cfg.write":          {ZhCN: "保存配置文件失败: %v", ZhTW: "儲存設定檔失敗: %v", En: "Failed to save the config file: %v"},
	"cfg.broken":         {ZhCN: "配置文件当前有错误，请先在文本编辑器中修正: %v", ZhTW: "設定檔目前有錯誤，請先在文字編輯器中修正: %v", En: "The config file has errors; fix it in a text editor first: %v"},
	"cfg.nosecret":       {ZhCN: "缺少 secret_access_key", ZhTW: "缺少 secret_access_key", En: "missing secret_access_key"},
	"cfg.nokey":          {ZhCN: "缺少 access_key_id 或 secret_access_key", ZhTW: "缺少 access_key_id 或 secret_access_key", En: "missing access_key_id or secret_access_key"},
	"cfg.badendpoint":    {ZhCN: "endpoint 需要是 http(s):// 开头的地址: %q", ZhTW: "endpoint 必須是 http(s):// 開頭的位址: %q", En: "endpoint must start with http(s)://: %q"},
	"cfg.needendpoint":   {ZhCN: "%s 需要 endpoint，例如 %s", ZhTW: "%s 需要 endpoint，例如 %s", En: "%s requires endpoint, e.g. %s"},
	"cfg.osspath":        {ZhCN: "oss 不支持 path-style，请删除 path_style 或设为 false", ZhTW: "oss 不支援 path-style，請刪除 path_style 或設為 false", En: "oss does not support path-style; remove path_style or set it to false"},
	"cfg.badtype":        {ZhCN: "不支持的 type: %q（可选 s3 / r2 / oss / cos / minio / other）", ZhTW: "不支援的 type: %q（可選 s3 / r2 / oss / cos / minio / other）", En: "unsupported type: %q (use s3 / r2 / oss / cos / minio / other)"},
	"cfg.noregion":       {ZhCN: "无法从 endpoint 推断 region，请填写 region", ZhTW: "無法從 endpoint 推斷 region，請填寫 region", En: "cannot infer region from endpoint; please set region"},
	"cfg.pathunknown":    {ZhCN: "配置文件路径未知", ZhTW: "設定檔路徑未知", En: "Config file path is unknown"},
	"cfg.notloaded":      {ZhCN: "配置尚未加载", ZhTW: "設定尚未載入", En: "Config not loaded"},
	"cfg.templatefail":   {ZhCN: "创建配置模板失败: %v", ZhTW: "建立設定範本失敗: %v", En: "Failed to create config template: %v"},
	"cfg.settingsfail":   {ZhCN: "保存设置失败: %v", ZhTW: "儲存設定失敗: %v", En: "Failed to save settings: %v"},

	// Storage operations
	"hint.network":  {ZhCN: "（无法连接到 endpoint，请检查地址和网络）", ZhTW: "（無法連線到 endpoint，請檢查位址與網路）", En: " (cannot reach the endpoint; check the URL and network)"},
	"hint.timeout":  {ZhCN: "（请求超时）", ZhTW: "（請求逾時）", En: " (request timed out)"},
	"st.check":      {ZhCN: "无法访问 %s", ZhTW: "無法存取 %s", En: "Cannot access %s"},
	"st.list":       {ZhCN: "列出对象失败", ZhTW: "列出物件失敗", En: "Failed to list objects"},
	"st.badfolder":  {ZhCN: "文件夹名称不能为空，也不能包含 /", ZhTW: "資料夾名稱不可為空，也不可包含 /", En: "Folder name must not be empty or contain /"},
	"st.mkdir":      {ZhCN: "创建文件夹失败", ZhTW: "建立資料夾失敗", En: "Failed to create folder"},
	"st.delete":     {ZhCN: "删除 %s 失败", ZhTW: "刪除 %s 失敗", En: "Failed to delete %s"},
	"st.expiry":     {ZhCN: "有效期需要在 1 秒到 7 天之间", ZhTW: "有效期限需介於 1 秒到 7 天之間", En: "Expiry must be between 1 second and 7 days"},
	"st.presign":    {ZhCN: "生成链接失败", ZhTW: "產生連結失敗", En: "Failed to generate link"},
	"st.head":       {ZhCN: "获取对象信息失败", ZhTW: "取得物件資訊失敗", En: "Failed to get object info"},
	"st.read":       {ZhCN: "读取对象失败", ZhTW: "讀取物件失敗", En: "Failed to read object"},
	"st.upload":     {ZhCN: "上传 %s 失败", ZhTW: "上傳 %s 失敗", En: "Failed to upload %s"},
	"st.download":   {ZhCN: "下载 %s 失败", ZhTW: "下載 %s 失敗", En: "Failed to download %s"},
	"st.unsafe":     {ZhCN: "对象名 %q 不能安全地保存到本地", ZhTW: "物件名稱 %q 無法安全地儲存到本機", En: "Object name %q cannot be saved locally safely"},
	"st.readlocal":  {ZhCN: "读取本地文件失败: %v", ZhTW: "讀取本機檔案失敗: %v", En: "Failed to read local files: %v"},
	"hint.nolist":   {ZhCN: "（没有列出对象的权限。浏览文件夹需要它：AWS / MinIO / R2 为 s3:ListBucket，阿里云为 oss:ListObjects，腾讯云为 cos:GetBucket）", ZhTW: "（沒有列出物件的權限。瀏覽資料夾需要它：AWS / MinIO / R2 為 s3:ListBucket，阿里雲為 oss:ListObjects，騰訊雲為 cos:GetBucket）", En: " (no permission to list objects, which browsing folders needs: s3:ListBucket on AWS / MinIO / R2, oss:ListObjects on Aliyun, cos:GetBucket on Tencent)"},
	"hint.denied":   {ZhCN: "（没有权限，请检查 AK 的授权范围）", ZhTW: "（沒有權限，請檢查 AK 的授權範圍）", En: " (access denied; check the key's permissions)"},
	"hint.sig":      {ZhCN: "（签名不匹配，请检查 secret_access_key、region 和 path_style）", ZhTW: "（簽章不符，請檢查 secret_access_key、region 與 path_style）", En: " (signature mismatch; check secret_access_key, region and path_style)"},
	"hint.ak":       {ZhCN: "（AccessKey 无效）", ZhTW: "（AccessKey 無效）", En: " (invalid access key)"},
	"hint.nobucket": {ZhCN: "（bucket 不存在）", ZhTW: "（bucket 不存在）", En: " (bucket does not exist)"},
	"hint.nokey":    {ZhCN: "（对象不存在）", ZhTW: "（物件不存在）", En: " (object does not exist)"},

	// App layer
	"app.imgbig":      {ZhCN: "图片超过 20MB，请下载后查看", ZhTW: "圖片超過 20MB，請下載後檢視", En: "Image is larger than 20 MB; download it to view"},
	"app.nopreview":   {ZhCN: "该文件类型不支持预览", ZhTW: "此檔案類型不支援預覽", En: "Preview is not available for this file type"},
	"app.nofiles":     {ZhCN: "没有可上传的文件", ZhTW: "沒有可上傳的檔案", En: "No files to upload"},
	"app.badmode":     {ZhCN: "未知的上传方式 %q", ZhTW: "未知的上傳方式 %q", En: "Unknown upload mode %q"},
	"app.dupkey":      {ZhCN: "有多个文件会上传成同一个对象 %q，请分开上传", ZhTW: "有多個檔案會上傳成同一個物件 %q，請分開上傳", En: "Several files would be uploaded as the same object %q; please upload them separately"},
	"app.nosel":       {ZhCN: "没有选择任何项目", ZhTW: "沒有選取任何項目", En: "Nothing selected"},
	"app.emptyfolder": {ZhCN: "所选文件夹中没有对象", ZhTW: "所選資料夾中沒有物件", En: "The selected folders contain no objects"},
	"app.title1":      {ZhCN: "%s", ZhTW: "%s", En: "%s"},
	"app.titleN":      {ZhCN: "%[1]s 等 %[2]d 项", ZhTW: "%[1]s 等 %[2]d 項", En: "%[1]s and %[3]d more"}, // args: first name, total, total-1
	"dlg.pickfiles":   {ZhCN: "选择要上传的文件", ZhTW: "選擇要上傳的檔案", En: "Choose files to upload"},
	"dlg.pickfolder":  {ZhCN: "选择要上传的文件夹", ZhTW: "選擇要上傳的資料夾", En: "Choose a folder to upload"},
	"dlg.saveto":      {ZhCN: "保存到", ZhTW: "儲存到", En: "Save as"},
	"dlg.dldir":       {ZhCN: "选择下载到的文件夹", ZhTW: "選擇下載目的資料夾", En: "Choose a download folder"},

	"app.title": {ZhCN: "对象存储管理器", ZhTW: "物件儲存管理器", En: "Object Storage Manager"},

	// macOS menu
	"menu.edit": {ZhCN: "编辑", ZhTW: "編輯", En: "Edit"},
}
