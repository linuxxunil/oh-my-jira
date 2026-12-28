-- 回寫開關綁定開啟時的環境：正式資料複製到 UAT 後不會沿用
ALTER TABLE projects ADD writeback_env text;
