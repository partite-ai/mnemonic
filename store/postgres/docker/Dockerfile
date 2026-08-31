# A PostgreSQL that the tests of this store run against.
#
# It is the pgvector image and the pg_textsearch extension, which are the two
# the store needs and which no published image holds together. pgvector comes
# with the base image; pg_textsearch is released as a Debian package inside a
# zip, one for each architecture.
#
# The image makes the extensions available; it creates none of them in a
# database. A store creates none either, so an application runs CREATE EXTENSION
# and the tests here do it for themselves.
#
# The server loads pg_textsearch at its start rather than on a statement, so it
# is named on the command line rather than installed here. A container started
# without that name serves every test of the built-in full-text search, and the
# tests of pg_textsearch skip.
#
#   docker build -t mnemonic-postgres store/postgres/docker
#
#   docker run -d --name mnemonic-postgres -p 5432:5432 \
#       -e POSTGRES_USER=mnemonic -e POSTGRES_PASSWORD=mnemonic \
#       -e POSTGRES_DB=mnemonic mnemonic-postgres \
#       -c shared_preload_libraries=pg_textsearch -c max_connections=300
#
#   MNEMONIC_POSTGRES_TEST_URL=postgres://mnemonic:mnemonic@localhost:5432/mnemonic \
#       go test ./store/postgres
#
# The suite runs against the built-in full-text search. Set
# MNEMONIC_POSTGRES_TEST_PG_TEXTSEARCH=1 to run the same tests against
# pg_textsearch, which is the other half of the cover.
#
# A run of the tests creates a database for each test, so max_connections is
# raised above the default of 100.

FROM pgvector/pgvector:pg17

RUN apt-get update \
 && apt-get install -y --no-install-recommends ca-certificates curl unzip \
 && rm -rf /var/lib/apt/lists/*

ARG PG_TEXTSEARCH_VERSION=v1.4.0

# TARGETARCH is set where the builder states a platform. Debian names the
# architecture the same way the release does, so it stands in where it is not.
ARG TARGETARCH
RUN set -eux; \
    arch="${TARGETARCH:-$(dpkg --print-architecture)}"; \
    curl -fsSL -o /tmp/pg_textsearch.zip \
      "https://github.com/timescale/pg_textsearch/releases/download/${PG_TEXTSEARCH_VERSION}/pg-textsearch-${PG_TEXTSEARCH_VERSION}-pg17-${arch}.zip"; \
    mkdir -p /tmp/pg_textsearch; \
    unzip -q /tmp/pg_textsearch.zip -d /tmp/pg_textsearch; \
    dpkg -i /tmp/pg_textsearch/*.deb; \
    rm -rf /tmp/pg_textsearch /tmp/pg_textsearch.zip; \
    # The build fails here rather than at the first test where the files are
    # not where the server reads them from.
    ls "$(pg_config --pkglibdir)/pg_textsearch.so"; \
    ls "$(pg_config --sharedir)/extension/pg_textsearch.control"
