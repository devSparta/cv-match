// Минимальные проверки без встроенных модулей среды и без скрытой магии тестового фреймворка.
export function assert(condition: boolean, message: string): void {
  if (!condition) throw new Error(`Проверка не пройдена: ${message}`);
}

// Сравниваем простые значения и сообщаем понятное место отказа.
export function equal<T>(actual: T, expected: T, message: string): void {
  assert(Object.is(actual, expected), `${message}; ожидалось ${String(expected)}, получено ${String(actual)}`);
}

// Для синтетических JSON-данных достаточно структурного сравнения.
export function deepEqual<T>(actual: T, expected: T, message: string): void {
  assert(JSON.stringify(actual) === JSON.stringify(expected), message);
}

// Проверяем, что Promise действительно отклоняется.
export async function rejects(action: () => Promise<unknown>, message: string): Promise<void> {
  let rejected = false;
  try {
    await action();
  } catch {
    rejected = true;
  }
  assert(rejected, message);
}
