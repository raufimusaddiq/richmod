-- +goose Up
ALTER TABLE merchant DROP CONSTRAINT IF EXISTS merchant_household_id_normalized_name_key;
ALTER TABLE merchant_alias DROP CONSTRAINT IF EXISTS merchant_alias_household_id_raw_name_key;

-- +goose Down
ALTER TABLE merchant ADD CONSTRAINT merchant_household_id_normalized_name_key UNIQUE (household_id, normalized_name);
ALTER TABLE merchant_alias ADD CONSTRAINT merchant_alias_household_id_raw_name_key UNIQUE (household_id, raw_name);