export type Cue = {
  start: number;
  end: number;
  image: string;
  x: number;
  y: number;
  width: number;
  height: number;
  sheetWidth: number;
  sheetHeight: number;
};
function seconds(timestamp: string) {
  return timestamp.split(':').reduce((n, v) => n * 60 + Number(v), 0);
}
export function cues(text: string, base: string): Cue[] {
  const result: Cue[] = [];
  for (const block of text.replaceAll('\r', '').split(/\n\s*\n/)) {
    const match = block.match(
      /([\d:.]+)\s+-->\s+([\d:.]+)[^\n]*\n(.+?)#xywh=(?:pixel:)?(\d+),(\d+),(\d+),(\d+)/,
    );
    if (!match) continue;
    const [, a, b, file, x, y, w, h] = match;
    const image = new URL(file, base);
    if (
      image.origin !== new URL(base).origin ||
      !image.pathname.startsWith('/api/media/') ||
      !+w ||
      !+h
    )
      continue;
    result.push({
      start: seconds(a),
      end: seconds(b),
      image: image.href,
      x: +x,
      y: +y,
      width: +w,
      height: +h,
      sheetWidth: 0,
      sheetHeight: 0,
    });
  }
  const size = text.match(/^NOTE sheet-size (\d{1,5}) (\d{1,5})\r?$/m);
  const bounds = new Map<string, [number, number]>();
  for (const cue of result) {
    const [width, height] = bounds.get(cue.image) ?? (size ? [+size[1], +size[2]] : [0, 0]);
    bounds.set(cue.image, [
      Math.max(width, cue.x + cue.width),
      Math.max(height, cue.y + cue.height),
    ]);
  }
  for (const cue of result)
    [cue.sheetWidth, cue.sheetHeight] = bounds.get(cue.image)!;
  return result;
}
