-- +goose Up
-- Stasiun yang boleh dilihat dan dikendalikan oleh seorang Operator.
CREATE TABLE user_stations (
    user_id    bigint NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    station_id bigint NOT NULL REFERENCES stations(id) ON DELETE CASCADE,
    PRIMARY KEY (user_id, station_id)
);
CREATE INDEX user_stations_station ON user_stations (station_id);

-- +goose Down
DROP TABLE user_stations;
