package config

import (
	"strings"

	"github.com/cornyk/object-storage-manager/internal/i18n"
)

// Template is the Simplified Chinese template.
var Template = TemplateFor(i18n.ZhCN)

// TemplateFor returns the config template for lang. All examples are commented
// out, so a fresh template parses to an empty config.
func TemplateFor(lang string) string {
	h, ok := templateHeaders[i18n.Normalize(lang)]
	if !ok {
		h = templateHeaders[i18n.ZhCN]
	}
	return strings.TrimLeft(h, "\n") + templateExamples
}

var templateHeaders = map[string]string{
	i18n.ZhCN: `
# 对象存储管理器配置文件
# 修改后在界面中点击“重新加载”即可生效。
# 本文件包含密钥，请勿提交到代码仓库或发给他人。
#
# 字段说明：
#   name               显示名称，不能重复
#   type               s3 | r2 | oss | cos | minio | other
#   endpoint           服务地址；type 为 s3 时可省略
#   region             区域；r2 默认 auto，oss/cos 可从 endpoint 推断，其余默认 us-east-1
#   access_key_id      AccessKey ID
#   secret_access_key  AccessKey Secret（含特殊字符时请用引号括起来）
#   session_token      可选，临时凭证使用
#   path_style         可选，true/false；minio、r2 默认 true，其余默认 false（oss 不支持 true）
#   buckets            可选，固定显示的 bucket 列表；AK 没有 ListBuckets 权限时必须填写
`,
	i18n.ZhTW: `
# 物件儲存管理器設定檔
# 修改後在介面中點擊「重新載入」即可生效。
# 本檔案包含金鑰，請勿提交到程式碼倉庫或傳給他人。
#
# 欄位說明：
#   name               顯示名稱，不可重複
#   type               s3 | r2 | oss | cos | minio | other
#   endpoint           服務位址；type 為 s3 時可省略
#   region             區域；r2 預設 auto，oss/cos 可從 endpoint 推斷，其餘預設 us-east-1
#   access_key_id      AccessKey ID
#   secret_access_key  AccessKey Secret（含特殊字元時請用引號括起來）
#   session_token      選填，臨時憑證使用
#   path_style         選填，true/false；minio、r2 預設 true，其餘預設 false（oss 不支援 true）
#   buckets            選填，固定顯示的 bucket 清單；AK 沒有 ListBuckets 權限時必須填寫
`,
	i18n.En: `
# Object Storage Manager configuration
# After editing, click "Reload" in the app to apply.
# This file contains secrets. Do not commit or share it.
#
# Fields:
#   name               display name, must be unique
#   type               s3 | r2 | oss | cos | minio | other
#   endpoint           service URL; optional when type is s3
#   region             r2 defaults to auto, oss/cos are inferred from endpoint, others default to us-east-1
#   access_key_id      access key ID
#   secret_access_key  secret key (quote it if it contains special characters)
#   session_token      optional, for temporary credentials
#   path_style         optional true/false; defaults to true for minio and r2, false otherwise (oss does not support true)
#   buckets            optional fixed bucket list; required when the key cannot call ListBuckets
`,
}

const templateExamples = `
connections:
  # - name: AWS S3
  #   type: s3
  #   region: ap-northeast-1
  #   access_key_id: AKIA...
  #   secret_access_key: "..."

  # - name: Cloudflare R2
  #   type: r2
  #   endpoint: https://<account_id>.r2.cloudflarestorage.com
  #   access_key_id: ...
  #   secret_access_key: "..."

  # - name: Aliyun OSS
  #   type: oss
  #   endpoint: https://oss-cn-hangzhou.aliyuncs.com
  #   access_key_id: LTAI...
  #   secret_access_key: "..."
  #   buckets: [my-bucket]

  # - name: Tencent COS
  #   type: cos
  #   endpoint: https://cos.ap-guangzhou.myqcloud.com
  #   access_key_id: AKID...
  #   secret_access_key: "..."
  #   buckets: [my-bucket-1250000000]

  # - name: MinIO
  #   type: minio
  #   endpoint: http://127.0.0.1:9000
  #   access_key_id: minioadmin
  #   secret_access_key: minioadmin
`
