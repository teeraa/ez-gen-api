BEGIN;

-- Marketplace affiliate mode. A shop is either the user's own store ('seller') or an affiliate
-- channel ('affiliate': the user promotes products owned and sold by other merchants for a
-- commission). The kind is chosen when the shop is created and never changes.
ALTER TABLE marketplace_shops ADD COLUMN kind text NOT NULL DEFAULT 'seller' CHECK (kind IN ('seller','affiliate'));

-- Where a product's data comes from. Every product so far is typed in by the user
-- ('manual_import'); official affiliate APIs or merchant feeds would add the other values.
-- Affiliate products also record the platform the merchant sells on, the product page, the
-- merchant's name, the commission the user was told (basis points, 1250 = 12.5 %; NULL = unknown),
-- when the price was last checked, and the program's promotion terms (what may not be said).
-- Stock and SKU stay 0 and '' for them: they belong to the merchant.
ALTER TABLE marketplace_products
  ADD COLUMN source_type text NOT NULL DEFAULT 'manual_import' CHECK (source_type IN ('manual_import','official_api','merchant_feed')),
  ADD COLUMN affiliate_platform text NOT NULL DEFAULT '' CHECK (affiliate_platform IN ('','tiktok_shop','shopee','lazada')),
  ADD COLUMN product_url text NOT NULL DEFAULT '' CHECK (char_length(product_url) <= 500),
  ADD COLUMN source_shop text NOT NULL DEFAULT '' CHECK (char_length(source_shop) <= 120),
  ADD COLUMN commission_bps integer CHECK (commission_bps IS NULL OR commission_bps BETWEEN 0 AND 10000),
  ADD COLUMN price_checked_at timestamptz,
  ADD COLUMN terms_note text NOT NULL DEFAULT '' CHECK (char_length(terms_note) <= 1000);

-- Affiliate links are their own records: one product can have several (per platform, per
-- campaign). The URL is stored exactly as the program gave it; nothing is appended to it.
CREATE TABLE marketplace_affiliate_links (
  id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  user_id uuid NOT NULL,
  product_id uuid NOT NULL REFERENCES marketplace_products(id) ON DELETE CASCADE,
  platform text NOT NULL CHECK (platform IN ('tiktok_shop','shopee','lazada')),
  affiliate_url text NOT NULL CHECK (char_length(affiliate_url) BETWEEN 1 AND 500),
  label text NOT NULL DEFAULT '' CHECK (char_length(label) <= 60),
  status text NOT NULL DEFAULT 'active' CHECK (status IN ('active','inactive')),
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  deleted_at timestamptz
);
CREATE INDEX marketplace_affiliate_links_product_idx ON marketplace_affiliate_links (product_id, user_id) WHERE deleted_at IS NULL;

-- A post records which affiliate link it used, so results can be traced to the link.
ALTER TABLE marketplace_publishes ADD COLUMN link_id uuid REFERENCES marketplace_affiliate_links(id) ON DELETE SET NULL;

COMMIT;
