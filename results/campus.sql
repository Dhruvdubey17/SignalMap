-- Summarizes the real readings phones sent on campus. `make campus-results` writes results/campus.json.
SELECT jsonb_pretty(jsonb_build_object(
  'source', 'real phones on Northeastern campus Wi-Fi',
  'first_reading', min(measured_at),
  'last_reading', max(measured_at),
  'readings', count(*),
  'devices', count(DISTINCT device_id),
  'platforms', (SELECT jsonb_object_agg(platform, n) FROM (SELECT platform, count(*) n FROM readings GROUP BY platform) p),
  'flagged_outliers', count(*) FILTER (WHERE outlier),
  'indoor_readings', count(*) FILTER (WHERE building_id IS NOT NULL),
  'outdoor_readings', count(*) FILTER (WHERE building_id IS NULL),
  'buildings', count(DISTINCT building_id),
  'building_floors', count(DISTINCT (building_id, floor)) FILTER (WHERE building_id IS NOT NULL),
  'spots', count(DISTINCT (building_id, floor, cell_x, cell_y)),
  'download_mbps', jsonb_build_object('min', round(min(download_mbps)::numeric, 1),
    'median', round((percentile_cont(0.5) WITHIN GROUP (ORDER BY download_mbps))::numeric, 1),
    'max', round(max(download_mbps)::numeric, 1)),
  'upload_mbps', jsonb_build_object('min', round(min(upload_mbps)::numeric, 1),
    'median', round((percentile_cont(0.5) WITHIN GROUP (ORDER BY upload_mbps))::numeric, 1),
    'max', round(max(upload_mbps)::numeric, 1)),
  'latency_ms', jsonb_build_object('min', round(min(latency_ms)::numeric, 1),
    'median', round((percentile_cont(0.5) WITHIN GROUP (ORDER BY latency_ms))::numeric, 1),
    'max', round(max(latency_ms)::numeric, 1))
))
FROM readings;
