#!/bin/sh
# Run from backend against a disposable test database only.
set -eu
: "${TEST_DATABASE_URL:?Set TEST_DATABASE_URL to an isolated PostgreSQL 17 database}"
fixtures=$(mktemp -d)
trap 'rm -rf "$fixtures"' EXIT
export TEST_MEDIA="$fixtures/natural" TEST_FORMATS="$fixtures/formats"
mkdir -p "$TEST_MEDIA/PictURES" "$TEST_FORMATS/GALLERY"
ffmpeg -v error -f lavfi -i testsrc2=size=480x270 -t 12 -g 50 -c:v libx264 "$TEST_MEDIA/movie.mp4"
cp "$TEST_MEDIA/movie.mp4" "$TEST_FORMATS/movie.mp4"
for ext in jpeg jpg png avif webp; do
  ffmpeg -v error -i "$TEST_MEDIA/movie.mp4" -frames:v 1 "$TEST_FORMATS/GALLERY/1.$ext"
done
for n in 10 2; do
  cp "$TEST_FORMATS/GALLERY/1.jpg" "$TEST_MEDIA/PictURES/img_$n.jpg"
done
ln -s "$TEST_FORMATS/GALLERY/1.jpg" "$TEST_MEDIA/PictURES/escape.jpg"
go test -race -count=1 ./...
