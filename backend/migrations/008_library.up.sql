CREATE TABLE library_settings (
    singleton boolean PRIMARY KEY DEFAULT true CHECK (singleton),
    path text NOT NULL DEFAULT '/media'
);
INSERT INTO library_settings DEFAULT VALUES;
