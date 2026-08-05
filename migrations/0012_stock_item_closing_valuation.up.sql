-- 0012_stock_item_closing_valuation.up.sql
ALTER TABLE tally.stock_items ADD COLUMN IF NOT EXISTS closing_balance NUMERIC(28,10);
ALTER TABLE tally.stock_items ADD COLUMN IF NOT EXISTS closing_value NUMERIC(28,10);
