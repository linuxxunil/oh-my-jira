-- 匯入的中繼資料上次從總部取得的值；重複匯入時據此分辨哪些欄位在本地改過。
CREATE TABLE hq_meta_base (
  kind text NOT NULL,
  local_id bigint NOT NULL,
  base jsonb NOT NULL,
  PRIMARY KEY (kind, local_id)
);
