# postgis/postgis images are amd64 only, so this adds PostGIS to the multi-arch postgres image.
FROM postgres:18
RUN apt-get update && apt-get install -y --no-install-recommends postgresql-18-postgis-3 \
 && rm -rf /var/lib/apt/lists/*
COPY init.sql /docker-entrypoint-initdb.d/
