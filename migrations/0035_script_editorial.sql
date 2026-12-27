-- The genre of a topic and the state of a script that was written before its footage.
CREATE TABLE topic_editorial (
 topic_id TEXT PRIMARY KEY REFERENCES topics(id) ON DELETE CASCADE,
 genre TEXT NOT NULL CHECK(genre<>'')
);
CREATE TABLE variant_editorial (
 variant_id TEXT PRIMARY KEY REFERENCES variants(id) ON DELETE CASCADE,
 order_key TEXT NOT NULL,
 approved INTEGER NOT NULL DEFAULT 0 CHECK(approved IN (0,1)),
 review TEXT NOT NULL DEFAULT '{}' CHECK(json_valid(review)),
 previous TEXT NOT NULL DEFAULT ''
);
CREATE INDEX variant_editorial_approved ON variant_editorial(order_key) WHERE approved=1;
