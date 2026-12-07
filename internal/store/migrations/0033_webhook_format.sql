-- 聊天平台的網址本身即機密：只保存檔案參照，url 留空。
ALTER TABLE deployment_webhook_endpoint_versions
    ADD COLUMN format text NOT NULL DEFAULT 'husky' CHECK (format IN ('husky', 'slack', 'teams')),
    ADD COLUMN url_ref text NOT NULL DEFAULT '';

-- 聊天平台不驗 Husky 簽章，簽章金鑰只在 husky 格式必填。
DO $$
DECLARE
    name text;
BEGIN
    SELECT conname INTO STRICT name FROM pg_constraint
    WHERE conrelid = 'deployment_webhook_endpoint_versions'::regclass AND contype = 'c'
      AND pg_get_constraintdef(oid) LIKE '%signing_key_ref%';
    EXECUTE format('ALTER TABLE deployment_webhook_endpoint_versions DROP CONSTRAINT %I', name);
END $$;

ALTER TABLE deployment_webhook_endpoint_versions
    ADD CONSTRAINT deployment_webhook_endpoint_versions_destination CHECK (
        (format = 'husky' AND url_ref = '' AND (NOT enabled OR signing_key_ref <> '')) OR
        (format <> 'husky' AND url = '' AND url_ref <> '' AND signing_key_ref = '')
    );
