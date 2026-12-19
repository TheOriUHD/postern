export function scan(): {
  keys: Map<string, string[]>;
  unwrapped: Array<{ where: string; text: string; why: string }>;
  dynamic: Array<{ where: string; text: string }>;
};
