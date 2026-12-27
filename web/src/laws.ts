import { lawIdOf } from "./filter.ts";

/** 根拠法令で絞り込んだときの説明。何に一致した結果で、何が漏れるかを書く。 */
export function lawNote(laws: [string, string][], q: string): string {
  const id = lawIdOf(q);
  if (!id) return "各事業の最新シートの根拠法令の欄に、この語を含む法令名が書かれた事業です。略称や書き方の違いは補いません。";
  // 同じ ID でも条まで書いた名前などがあるので、いちばん短い名前を代表にする
  const names = laws.filter(([n, i]) => i === id && n).map(([n]) => n);
  const name = names.sort((a, b) => a.length - b.length)[0];
  return `各事業の最新シートの根拠法令の欄に、法令ID ${id}${name ? `（${name}）` : ""}が書かれた事業です。法令ID の記載がない・形式の崩れた事業は含まれないので、法令名でも探してください。`;
}
