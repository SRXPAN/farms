CREATE TABLE producer_plans (
 brand_id TEXT NOT NULL REFERENCES brands(id) ON DELETE CASCADE,
 revision INTEGER NOT NULL CHECK(revision>0),
 draft TEXT NOT NULL CHECK(json_valid(draft) AND json_type(draft)='object'),
 PRIMARY KEY(brand_id,revision)
);
