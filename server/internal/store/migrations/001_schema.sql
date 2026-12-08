CREATE EXTENSION IF NOT EXISTS postgis;

CREATE TABLE campus (
  id int PRIMARY KEY CHECK (id = 1),
  outline geometry(MultiPolygon, 4326) NOT NULL,
  fetched_at timestamptz NOT NULL
);

CREATE TABLE buildings (
  id bigint PRIMARY KEY, -- the OSM way id, or the negative relation id
  name text,
  levels int,
  outline geometry(MultiPolygon, 4326) NOT NULL
);
CREATE INDEX ON buildings USING gist (outline);

CREATE TABLE readings (
  id bigserial PRIMARY KEY,
  device_id uuid NOT NULL,
  measured_at timestamptz NOT NULL,
  received_at timestamptz NOT NULL DEFAULT now(),
  building_id bigint REFERENCES buildings (id),
  floor int,
  cell_x int NOT NULL,
  cell_y int NOT NULL,
  accuracy_m real NOT NULL,
  download_mbps double precision NOT NULL,
  upload_mbps double precision NOT NULL,
  latency_ms double precision NOT NULL,
  signal int,
  platform text NOT NULL CHECK (platform IN ('ios', 'android')),
  outlier boolean NOT NULL DEFAULT false
);
CREATE INDEX ON readings (building_id, floor, cell_x, cell_y, measured_at);
CREATE INDEX ON readings (device_id, measured_at);
