export interface Suggestion {
  text: string;
  hint?: string;
}

export interface SuggestionState {
  start: number;
  items: Suggestion[];
  selected: number;
}

export function commonPrefix(items: Suggestion[]): string {
  if (!items.length) return "";
  let prefix = items[0].text;
  for (const item of items.slice(1)) {
    let i = 0;
    while (i < prefix.length && i < item.text.length && prefix[i] === item.text[i]) i++;
    prefix = prefix.slice(0, i);
    if (!prefix) break;
  }
  return prefix;
}

  export function matchSuggestions(items: Suggestion[], partial: string): Suggestion[] {
    const p = partial.toLowerCase();
    return items.filter((i) => i.text.toLowerCase().startsWith(p));
  }
