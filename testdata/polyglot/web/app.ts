// Draws the page.
import { greet } from './greet';

export function draw(a: number, b: number, c: number, d: number, e: number, f: number): string {
  if (a > b) {
    return greet('a');
  }
  return greet('b');
}
