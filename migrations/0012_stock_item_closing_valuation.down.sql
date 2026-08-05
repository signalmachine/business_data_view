-- 0012_stock_item_closing_valuation.down.sql
ALTER TABLE tally.stock_items DROP COLUMN IF EXISTS closing_balance;
ALTER TABLE tally.stock_items DROP COLUMN IF EXISTS closing_value;
