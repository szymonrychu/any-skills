-- +goose Up

-- Reference of the exported image of a published version; NULL until exported.
ALTER TABLE skill_versions ADD COLUMN artifact TEXT;
