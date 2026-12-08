-- When the worker tagged the creative. The worker sets it in the same UPDATE that settles a
-- pending creative as tagged, so only taggings from now on carry a time. Creatives tagged
-- earlier keep NULL on purpose: their updated_at is not filled in as a tagging time.
ALTER TABLE creatives ADD COLUMN tagged_at timestamptz;
