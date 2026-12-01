/** Class of the marks that show the matches of a search in a procedure. */
export const HIT_CLASS = 'proc-hit';

/** Where matches are not looked for: the actions of the code blocks. */
const SKIP = 'button, .proc-bar, script, style';

/**
 * Marks every match of query (case-insensitive, as typed) in root's text
 * and returns the marks in document order. Earlier marks are removed
 * first, so it can run again on every keystroke; an empty query only
 * removes them. Buttons and the code blocks' bars are left alone.
 */
export function highlight(root: HTMLElement, query: string): HTMLElement[] {
  clear(root);
  const q = query.trim();
  if (!q) {
    return [];
  }
  const re = new RegExp(q.replace(/[.*+?^${}()|[\]\\]/g, '\\$&'), 'gi');
  const doc = root.ownerDocument;
  const walker = doc.createTreeWalker(root, NodeFilter.SHOW_TEXT, {
    acceptNode: (n) => (n.parentElement?.closest(SKIP) ? NodeFilter.FILTER_REJECT : NodeFilter.FILTER_ACCEPT),
  });
  const nodes: Text[] = [];
  for (let n = walker.nextNode(); n; n = walker.nextNode()) {
    nodes.push(n as Text);
  }
  const marks: HTMLElement[] = [];
  for (const node of nodes) {
    const text = node.data;
    re.lastIndex = 0;
    let m: RegExpExecArray | null;
    let last = 0;
    const parts: Node[] = [];
    while ((m = re.exec(text)) !== null) {
      if (m[0] === '') {
        re.lastIndex++;
        continue;
      }
      if (m.index > last) {
        parts.push(doc.createTextNode(text.slice(last, m.index)));
      }
      const mark = doc.createElement('mark');
      mark.className = HIT_CLASS;
      mark.textContent = m[0];
      parts.push(mark);
      marks.push(mark);
      last = m.index + m[0].length;
    }
    if (parts.length === 0) {
      continue;
    }
    if (last < text.length) {
      parts.push(doc.createTextNode(text.slice(last)));
    }
    node.replaceWith(...parts);
  }
  return marks;
}

/** Removes the marks, leaving the text as it was. */
export function clear(root: HTMLElement): void {
  const marks = root.querySelectorAll(`mark.${HIT_CLASS}`);
  if (marks.length === 0) {
    return;
  }
  marks.forEach((m) => m.replaceWith(...Array.from(m.childNodes)));
  root.normalize();
}
