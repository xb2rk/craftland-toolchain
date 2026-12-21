import { cat, sized, u } from "../src/wasm";

function section(id: number, payload: Buffer): Buffer {
  return cat([id], sized(payload));
}

/**
 * Minimal valid module with one imported `env.emscripten_get_now` function
 * and one exported function `run` whose body is supplied by the caller.
 */
export function makeWasm(body: number[] = [0x41, 7]): Buffer {
  // type 0: () -> f64 (env.emscripten_get_now); type 1: () -> i32 (run).
  const type = cat([2, 0x60, 0, 1, 0x7c, 0x60, 0, 1, 0x7f]);
  const importEntry = cat(
    [1],
    sized(Buffer.from("env")),
    sized(Buffer.from("emscripten_get_now")),
    [0],
    u(0),
  );
  const functions = cat([1], u(1));
  const globals = cat([0]);
  const exports = cat([1], sized(Buffer.from("run")), [0], u(1));
  const code = cat([1], sized(cat([0], body, [0x0b])));
  return cat(
    Buffer.from([0x00, 0x61, 0x73, 0x6d, 0x01, 0x00, 0x00, 0x00]),
    section(1, type),
    section(2, importEntry),
    section(3, functions),
    section(6, globals),
    section(7, exports),
    section(10, code),
  );
}
