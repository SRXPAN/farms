-- Local owner decisions are independent of the metadata supplied by the artist.
CREATE TABLE art_library (
 brand_id TEXT NOT NULL REFERENCES brands(id),
 digest TEXT NOT NULL,
 character TEXT NOT NULL,
 edition INTEGER NOT NULL,
 manifest TEXT NOT NULL CHECK(json_valid(manifest)),
 status TEXT NOT NULL DEFAULT 'pending' CHECK(status IN ('pending','approved','revoked')),
 revision INTEGER NOT NULL DEFAULT 1,
 permission TEXT NOT NULL DEFAULT '{}',
 coverage TEXT NOT NULL DEFAULT '{}' CHECK(json_valid(coverage)),
 PRIMARY KEY(brand_id,digest),
 UNIQUE(brand_id,character,edition)
);
CREATE TABLE art_cast (
 variant_id TEXT PRIMARY KEY REFERENCES variants(id) ON DELETE CASCADE,
 brand_id TEXT NOT NULL,
 digest TEXT NOT NULL,
 FOREIGN KEY(brand_id,digest) REFERENCES art_library(brand_id,digest)
);
CREATE TABLE art_pictures (
 shot_id TEXT PRIMARY KEY REFERENCES topic_shots(id) ON DELETE CASCADE,
 topic_id TEXT NOT NULL REFERENCES topics(id) ON DELETE CASCADE,
 brand_id TEXT NOT NULL,
 digest TEXT NOT NULL,
 asset TEXT NOT NULL,
 scenes TEXT NOT NULL DEFAULT '[]',
 UNIQUE(topic_id,digest,asset),
 FOREIGN KEY(brand_id,digest) REFERENCES art_library(brand_id,digest)
);
CREATE INDEX art_pictures_pack ON art_pictures(brand_id,digest);
