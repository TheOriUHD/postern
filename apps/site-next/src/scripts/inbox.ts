const demo = document.querySelector<HTMLElement>('.inbox-demo')!;
const labels = JSON.parse(demo.dataset.labels!) as Record<string, any>;
const get = (selector: string) => demo.querySelector<HTMLElement>(selector)!;
const buttons = (selector: string) => [...demo.querySelectorAll<HTMLButtonElement>(selector)];
const messages = buttons('.message');
const headings = [...demo.querySelectorAll<HTMLElement>('.group')];
const letters = [...demo.querySelectorAll('article')];
const originals = messages.map(m => ({ ...m.dataset }));
const filters = buttons('[data-filter]');
const actions = buttons('[data-action]:not([data-account])');
const accountItems = buttons('[data-account]').filter(b => b.getAttribute('role') === 'menuitemradio');
const field = demo.querySelector('input')!;
const unread = get('.toolbar [data-unread]');
const frame = get('.window');
const sidebar = get('.sidebar');
const compact = matchMedia('(max-width: 700px)');
const list = get('.messages');
const letter = get('.letter');
const toast = get('.toast');
const menuButton = get('.account-menu');
const menu = get('.menu-pop');
const viewKeys = ['inbox', 'starred', 'snoozed', 'followups', 'drafts', 'sent', 'archive', 'all', 'junk', 'trash', 'subs', 'attachments'];
let view = 'inbox';
let account: number | null = null; // null: all accounts
let selection = 'inbox'; // what the sidebar highlights: a view or mb:N
let current: HTMLButtonElement | undefined = messages[0];
let toastTimer = 0;

function belongs(m: HTMLButtonElement, key: string, only: number | null = account) {
  const { folder, star, sub, attach } = m.dataset;
  if (only !== null && Number(m.dataset.account) !== only) return false;
  const gone = folder === 'trash' || folder === 'junk';
  switch (key) {
    case 'inbox': return folder === 'inbox';
    case 'starred': return star === 'true' && !gone;
    case 'all': return !gone;
    case 'subs': return sub === 'true' && folder !== 'trash';
    case 'attachments': return attach === 'true' && folder !== 'trash';
    case 'snoozed': case 'followups': return false;
    default: return folder === key;
  }
}
function say(message: string) {
  toast.textContent = message;
  window.clearTimeout(toastTimer);
  toastTimer = window.setTimeout(() => { toast.textContent = ''; }, 2600);
}
function showMessage(m: HTMLButtonElement | undefined) {
  current = m;
  const index = m ? messages.indexOf(m) : -1;
  letters.forEach((article, i) => { article.hidden = i !== index; });
  messages.forEach(row => row.setAttribute('aria-current', String(row === m)));
  for (const control of actions) {
    const action = control.dataset.action;
    control.disabled = !m;
    const { star, folder } = m?.dataset ?? {};
    if (action === 'delete') control.hidden = folder === 'trash';
    if (action === 'junk') control.hidden = folder === 'junk';
    if (action === 'star') control.setAttribute('aria-pressed', String(star === 'true'));
    if (action === 'archive') {
      control.title = folder === 'archive' || folder === 'trash' || folder === 'junk' ? labels.restore : labels.archive;
      control.setAttribute('aria-label', control.title);
    }
  }
  if (!m) frame.classList.remove('reading');
}
function render() {
  const query = field.value.trim().toLowerCase();
  const onlyUnread = unread.getAttribute('aria-pressed') === 'true';
  for (const button of filters) {
    const key = button.dataset.filter!;
    button.setAttribute('aria-pressed', String(key === selection));
    let count = 0;
    if (key === 'inbox') count = messages.filter(m => belongs(m, 'inbox', null) && m.dataset.unread === 'true').length;
    else if (key === 'drafts') count = messages.filter(m => m.dataset.folder === 'drafts').length;
    else if (key.startsWith('mb:')) count = messages.filter(m => belongs(m, 'inbox', Number(key.slice(3))) && m.dataset.unread === 'true').length;
    button.querySelector('.count')!.textContent = count ? String(count) : '';
  }
  let previous = '';
  messages.forEach((m, i) => {
    const isUnread = m.dataset.unread === 'true';
    const hide = !belongs(m, view) || (onlyUnread && !isUnread) || !letters[i].textContent!.toLowerCase().includes(query);
    m.hidden = hide;
    const heading = headings[i];
    heading.hidden = hide || m.dataset.group === previous;
    if (!hide) previous = m.dataset.group!;
    m.querySelector('.state')!.textContent = `${isUnread ? labels.unreadWord + ' ' : ''}${m.dataset.star === 'true' ? labels.starredWord + ' ' : ''}`;
  });
  const shown = messages.filter(m => !m.hidden);
  const first = shown[0];
  const title = selection.startsWith('mb:') ? get(`[data-filter="${selection}"] .label`).textContent! : labels.views[viewKeys.indexOf(view)];
  get('.folder-name').textContent = title;
  const count = messages.filter(m => belongs(m, view) && m.dataset.unread === 'true').length;
  get('.unread-line').textContent = count ? `· ${count} ${labels.unread}` : '';
  get('.account-label').textContent = account === null ? labels.allAccounts : get(`.menu-pop [data-account="${account}"]`).textContent!;
  const lead = get('.lead-dot');
  lead.classList.toggle('dots', account === null);
  lead.classList.toggle('dot', account !== null);
  if (account !== null) lead.style.setProperty('--c', get(`.menu-pop [data-account="${account}"] .dot`).style.getPropertyValue('--c'));
  accountItems.forEach(item => item.setAttribute('aria-checked', String(item.dataset.account === (account === null ? 'all' : String(account)))));
  get('.no-mail').hidden = !!first;
  get('.no-mail strong').textContent = query ? labels.noMatch : onlyUnread ? labels.noUnread : `${title} ${labels.empty}`;
  get('.no-mail button').hidden = view === 'inbox' && account === null;
  if (current?.hidden || !current) letter.scrollTop = 0;
  const wasReading = frame.classList.contains('reading');
  showMessage(current && !current.hidden ? current : first);
  if (compact.matches && wasReading && current !== first) frame.classList.remove('reading');
}
function search(open: boolean) {
  get('[data-search-toggle]').setAttribute('aria-expanded', String(open));
  get('.search-field').hidden = !open;
  field.value = '';
  if (open) field.focus();
}
function select(key: string) {
  selection = key;
  if (key.startsWith('mb:')) { view = 'inbox'; account = Number(key.slice(3)); } else { view = key; account = null; }
  search(false);
  closeMenu();
  sidebar.classList.remove('show-side');
  frame.classList.remove('reading');
  unread.setAttribute('aria-pressed', 'false');
  list.scrollTop = 0;
  current = undefined;
  render();
}
function chooseAccount(value: string) {
  account = value === 'all' ? null : Number(value);
  selection = account !== null && view === 'inbox' ? `mb:${account}` : view;
  closeMenu();
  list.scrollTop = 0;
  current = undefined;
  frame.classList.remove('reading');
  render();
}
function openMenu(open: boolean) {
  menu.hidden = !open;
  menuButton.setAttribute('aria-expanded', String(open));
  if (open) menu.querySelector<HTMLElement>('[aria-checked=true]')?.focus();
}
function closeMenu() { openMenu(false); }
function openMessage(m: HTMLButtonElement) {
  current = m;
  if (unread.getAttribute('aria-pressed') !== 'true') m.dataset.unread = 'false';
  frame.classList.add('reading');
  sidebar.classList.remove('show-side');
  letter.scrollTop = 0;
  render();
  if (compact.matches) get('[data-back]').focus({ preventScroll: true });
  else if (m.offsetTop < list.scrollTop || m.offsetTop + m.offsetHeight > list.scrollTop + list.clientHeight) {
    list.scrollTop = m.offsetTop - list.offsetTop - 8;
  }
}
messages.forEach(m => m.onclick = () => openMessage(m));
filters.forEach(b => b.onclick = () => select(b.dataset.filter!));
buttons('[data-side]').forEach(button => button.onclick = () => {
  if (matchMedia('(max-width: 940px)').matches) sidebar.classList.toggle('show-side');
  else demo.classList.toggle('hide-sidebar');
  buttons('[data-side]').find(b => b.offsetWidth > 0)?.focus({ preventScroll: true });
});
buttons('[data-note]').forEach(b => b.onclick = () => say(labels.preview));
get('[data-back]').onclick = () => {
  frame.classList.remove('reading');
  current?.focus({ preventScroll: true });
};
get('[data-search-toggle]').onclick = () => { search(get('.search-field').hidden); render(); };
field.oninput = render;
field.onkeydown = e => {
  if (e.key === 'Escape') { search(false); render(); get('[data-search-toggle]').focus(); }
};
unread.onclick = () => {
  unread.setAttribute('aria-pressed', String(unread.getAttribute('aria-pressed') !== 'true'));
  render();
};
menuButton.onclick = () => openMenu(menu.hidden);
accountItems.forEach(item => item.onclick = () => { chooseAccount(item.dataset.account!); menuButton.focus(); });
menu.onkeydown = e => {
  const items = accountItems;
  const at = items.indexOf(document.activeElement as HTMLButtonElement);
  if (e.key === 'Escape') { closeMenu(); menuButton.focus(); }
  else if (e.key === 'ArrowDown') { e.preventDefault(); items[(at + 1) % items.length].focus(); }
  else if (e.key === 'ArrowUp') { e.preventDefault(); items[(at + items.length - 1) % items.length].focus(); }
};
document.addEventListener('click', e => {
  if (!menu.hidden && !(e.target as Element).closest('.account-bar')) closeMenu();
});
get('.no-mail button').onclick = () => select('inbox');
get('.reset').onclick = () => {
  messages.forEach((m, i) => Object.assign(m.dataset, originals[i]));
  demo.classList.remove('hide-sidebar');
  select('inbox');
  say(labels.resetDone);
};
actions.forEach(button => button.onclick = () => {
  if (!current) return;
  const data = current.dataset;
  switch (button.dataset.action) {
    case 'star': data.star = String(data.star !== 'true'); break;
    case 'archive': data.folder = ['archive', 'trash', 'junk'].includes(data.folder!) ? 'inbox' : 'archive'; break;
    case 'delete': data.folder = 'trash'; break;
    case 'junk': data.folder = 'junk'; break;
  }
  render();
});
render();
