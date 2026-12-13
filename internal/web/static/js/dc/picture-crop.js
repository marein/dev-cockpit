const clamp = (value, low, high) => Math.min(high, Math.max(low, value));

function side(at, low, high, reach) {
  const toLow = Math.abs(at - low);
  const toHigh = Math.abs(at - high);
  if (Math.min(toLow, toHigh) > reach) return 0;
  return toLow < toHigh ? -1 : 1;
}

// A frame that still covers the whole picture cannot move, a drag from its
// inside draws a new one like a drag from outside.
export function grabCrop(frame, point, reach, whole) {
  const within = (at, low, high) => at >= low - reach && at <= high + reach;
  if (within(point.x, frame.x0, frame.x1) && within(point.y, frame.y0, frame.y1)) {
    const h = side(point.x, frame.x0, frame.x1, reach);
    const v = side(point.y, frame.y0, frame.y1, reach);
    if (h || v) return { h, v, frame };
    if (!whole) return { move: point, frame };
  }
  return { fresh: point };
}

export function pullCrop(grab, point, bounds) {
  const x = clamp(point.x, bounds.x0, bounds.x1);
  const y = clamp(point.y, bounds.y0, bounds.y1);
  if (grab.fresh) {
    const from = { x: clamp(grab.fresh.x, bounds.x0, bounds.x1), y: clamp(grab.fresh.y, bounds.y0, bounds.y1) };
    return { x0: Math.min(from.x, x), y0: Math.min(from.y, y), x1: Math.max(from.x, x), y1: Math.max(from.y, y) };
  }
  let { x0, y0, x1, y1 } = grab.frame;
  if (grab.move) {
    const dx = clamp(point.x - grab.move.x, bounds.x0 - x0, bounds.x1 - x1);
    const dy = clamp(point.y - grab.move.y, bounds.y0 - y0, bounds.y1 - y1);
    return { x0: x0 + dx, y0: y0 + dy, x1: x1 + dx, y1: y1 + dy };
  }
  if (grab.h < 0) x0 = x;
  if (grab.h > 0) x1 = x;
  if (grab.v < 0) y0 = y;
  if (grab.v > 0) y1 = y;
  return { x0: Math.min(x0, x1), y0: Math.min(y0, y1), x1: Math.max(x0, x1), y1: Math.max(y0, y1) };
}

// The frame lies over any picture, so it is drawn in white on a dark edge
// and not in a color of the theme. All boxes are in the canvas's own pixels.
const SHADE = "rgba(0, 0, 0, 0.55)";
const EDGE = "rgba(0, 0, 0, 0.6)";
const LINE = "#fff";
const GRIP = 16;

export function paintCrop(ctx, picture, frame, ratio) {
  const width = frame.right - frame.left;
  const height = frame.bottom - frame.top;
  ctx.save();
  ctx.setTransform(1, 0, 0, 1, 0, 0);
  ctx.fillStyle = SHADE;
  ctx.beginPath();
  ctx.rect(picture.left, picture.top, picture.right - picture.left, picture.bottom - picture.top);
  ctx.rect(frame.left, frame.top, width, height);
  ctx.fill("evenodd");
  const grip = Math.min(GRIP * ratio, width / 3, height / 3);
  const grips = new Path2D();
  for (const [x, dx] of [[frame.left, 1], [frame.right, -1]]) {
    for (const [y, dy] of [[frame.top, 1], [frame.bottom, -1]]) {
      grips.moveTo(x + dx * grip, y);
      grips.lineTo(x, y);
      grips.lineTo(x, y + dy * grip);
    }
  }
  const midX = (frame.left + frame.right) / 2;
  const midY = (frame.top + frame.bottom) / 2;
  for (const y of [frame.top, frame.bottom]) {
    grips.moveTo(midX - grip / 2, y);
    grips.lineTo(midX + grip / 2, y);
  }
  for (const x of [frame.left, frame.right]) {
    grips.moveTo(x, midY - grip / 2);
    grips.lineTo(x, midY + grip / 2);
  }
  ctx.lineJoin = "miter";
  ctx.lineCap = "square";
  for (const [color, line, bold] of [[EDGE, 3, 6], [LINE, 1, 4]]) {
    ctx.strokeStyle = color;
    ctx.lineWidth = line * ratio;
    ctx.strokeRect(frame.left, frame.top, width, height);
    ctx.lineWidth = bold * ratio;
    ctx.stroke(grips);
  }
  ctx.restore();
}
