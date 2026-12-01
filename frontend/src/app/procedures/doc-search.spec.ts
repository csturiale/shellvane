import { HIT_CLASS, clear, highlight } from './doc-search';
import { renderProcedure } from './markdown';

const labels = { paste: 'Paste', run: 'Run', copy: 'Copy', done: 'Done' };

describe('search in a procedure', () => {
  function article(md: string): HTMLElement {
    const el = document.createElement('article');
    el.innerHTML = renderProcedure(md, 'x.md', labels).html;
    return el;
  }

  it('marks every match, in order, whatever the case', () => {
    const el = article('# Restore pods\n\nScale **the pods** down.\n\n```bash\nkubectl get pods -n shop-prd\n```');
    const marks = highlight(el, 'POD');
    expect(marks.map((m) => m.textContent)).toEqual(['pod', 'pod', 'pod']);
    expect(el.querySelectorAll(`mark.${HIT_CLASS}`).length).toBe(3);
    expect(marks[2].closest('pre')).not.toBeNull();
  });

  it('leaves the buttons and the text as they were', () => {
    const el = article('Run it.\n\n```sh\nrun-backup --run\n```');
    const before = el.innerHTML;
    const marks = highlight(el, 'run');
    expect(marks.length).toBe(3);
    expect(el.querySelector('button[data-act="run"]')!.textContent).toBe('Run');
    expect(el.querySelector('.proc-bar mark')).toBeNull();
    clear(el);
    expect(el.innerHTML).toBe(before);
  });

  it('takes the query literally and runs again on every keystroke', () => {
    const el = article('Costs $5 (or 5$) per [item](https://example.com).');
    expect(highlight(el, '$5 (').length).toBe(1);
    expect(highlight(el, '5').length).toBe(2);
    expect(el.querySelectorAll('mark').length).toBe(2);
    expect(highlight(el, '  ').length).toBe(0);
    expect(el.querySelectorAll('mark').length).toBe(0);
    expect(highlight(el, 'nothing here').length).toBe(0);
  });
});
