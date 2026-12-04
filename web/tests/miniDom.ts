/* Minimal in-memory DOM shim for offline React 18 component & hook testing in Node. */

type ListenerEntry = {
  fn: (ev: any) => void;
  capture: boolean;
};

export class MiniEvent {
  type: string;
  bubbles: boolean;
  cancelable: boolean;
  defaultPrevented = false;
  cancelBubble = false;
  immediateStop = false;
  target: any = null;
  currentTarget: any = null;
  eventPhase = 0;
  timeStamp = Date.now();
  nativeEvent: any;

  constructor(type: string, init: { bubbles?: boolean; cancelable?: boolean } = {}) {
    this.type = type;
    this.bubbles = Boolean(init.bubbles);
    this.cancelable = Boolean(init.cancelable);
    this.nativeEvent = this;
  }

  preventDefault() {
    if (this.cancelable) {
      this.defaultPrevented = true;
    }
  }

  stopPropagation() {
    this.cancelBubble = true;
  }

  stopImmediatePropagation() {
    this.cancelBubble = true;
    this.immediateStop = true;
  }
}

export class MiniMouseEvent extends MiniEvent {
  button: number;
  clientX: number;
  clientY: number;

  constructor(
    type: string,
    init: { bubbles?: boolean; cancelable?: boolean; button?: number; clientX?: number; clientY?: number } = {}
  ) {
    super(type, init);
    this.button = init.button ?? 0;
    this.clientX = init.clientX ?? 0;
    this.clientY = init.clientY ?? 0;
  }
}

export class MiniKeyboardEvent extends MiniEvent {
  key: string;
  code: string;
  keyCode: number;
  shiftKey: boolean;
  ctrlKey: boolean;
  altKey: boolean;
  metaKey: boolean;
  isComposing: boolean;

  constructor(
    type: string,
    init: {
      bubbles?: boolean;
      cancelable?: boolean;
      key?: string;
      code?: string;
      keyCode?: number;
      shiftKey?: boolean;
      ctrlKey?: boolean;
      altKey?: boolean;
      metaKey?: boolean;
      isComposing?: boolean;
    } = {}
  ) {
    super(type, init);
    this.key = init.key ?? '';
    this.code = init.code ?? '';
    this.keyCode = init.keyCode ?? 0;
    this.shiftKey = Boolean(init.shiftKey);
    this.ctrlKey = Boolean(init.ctrlKey);
    this.altKey = Boolean(init.altKey);
    this.metaKey = Boolean(init.metaKey);
    this.isComposing = Boolean(init.isComposing);
  }
}

export class MiniNode {
  nodeType: number;
  nodeName: string;
  ownerDocument: MiniDocument | null = null;
  parentNode: MiniNode | null = null;
  childNodes: MiniNode[] = [];
  _listeners: Map<string, ListenerEntry[]> = new Map();

  static ELEMENT_NODE = 1;
  static TEXT_NODE = 3;
  static COMMENT_NODE = 8;
  static DOCUMENT_NODE = 9;
  static DOCUMENT_FRAGMENT_NODE = 11;

  constructor(nodeType: number, nodeName: string, ownerDocument: MiniDocument | null) {
    this.nodeType = nodeType;
    this.nodeName = nodeName;
    this.ownerDocument = ownerDocument;
  }

  get parentElement(): MiniElement | null {
    return this.parentNode && this.parentNode.nodeType === MiniNode.ELEMENT_NODE
      ? (this.parentNode as MiniElement)
      : null;
  }

  get firstChild(): MiniNode | null {
    return this.childNodes[0] ?? null;
  }

  get lastChild(): MiniNode | null {
    return this.childNodes[this.childNodes.length - 1] ?? null;
  }

  get nextSibling(): MiniNode | null {
    if (!this.parentNode) return null;
    const idx = this.parentNode.childNodes.indexOf(this);
    return idx >= 0 && idx + 1 < this.parentNode.childNodes.length
      ? this.parentNode.childNodes[idx + 1]
      : null;
  }

  get previousSibling(): MiniNode | null {
    if (!this.parentNode) return null;
    const idx = this.parentNode.childNodes.indexOf(this);
    return idx > 0 ? this.parentNode.childNodes[idx - 1] : null;
  }

  contains(other: MiniNode | null): boolean {
    let cur: MiniNode | null = other;
    while (cur) {
      if (cur === this) return true;
      cur = cur.parentNode;
    }
    return false;
  }

  appendChild<T extends MiniNode>(node: T): T {
    if (node.nodeType === MiniNode.DOCUMENT_FRAGMENT_NODE) {
      for (const child of [...node.childNodes]) {
        this.appendChild(child);
      }
      return node;
    }
    if (node.parentNode) {
      node.parentNode.removeChild(node);
    }
    node.parentNode = this;
    this.childNodes.push(node);
    return node;
  }

  insertBefore<T extends MiniNode>(node: T, refNode: MiniNode | null): T {
    if (!refNode) {
      return this.appendChild(node);
    }
    if (node.nodeType === MiniNode.DOCUMENT_FRAGMENT_NODE) {
      for (const child of [...node.childNodes]) {
        this.insertBefore(child, refNode);
      }
      return node;
    }
    if (node.parentNode) {
      node.parentNode.removeChild(node);
    }
    const idx = this.childNodes.indexOf(refNode);
    if (idx < 0) {
      return this.appendChild(node);
    }
    node.parentNode = this;
    this.childNodes.splice(idx, 0, node);
    return node;
  }

  removeChild<T extends MiniNode>(node: T): T {
    const idx = this.childNodes.indexOf(node);
    if (idx >= 0) {
      this.childNodes.splice(idx, 1);
      node.parentNode = null;
    }
    return node;
  }

  replaceChild<T extends MiniNode>(newChild: MiniNode, oldChild: T): T {
    const idx = this.childNodes.indexOf(oldChild);
    if (idx >= 0) {
      if (newChild.parentNode) newChild.parentNode.removeChild(newChild);
      oldChild.parentNode = null;
      newChild.parentNode = this;
      this.childNodes.splice(idx, 1, newChild);
    }
    return oldChild;
  }

  get textContent(): string {
    return this.childNodes.map((c) => c.textContent).join('');
  }

  set textContent(val: string) {
    for (const c of this.childNodes) c.parentNode = null;
    this.childNodes = [];
    const str = val == null ? '' : String(val);
    if (str.length > 0 && this.ownerDocument) {
      this.appendChild(this.ownerDocument.createTextNode(str));
    }
  }

  addEventListener(type: string, fn: any, opts?: boolean | { capture?: boolean }) {
    if (typeof fn !== 'function') return;
    const capture = typeof opts === 'boolean' ? opts : Boolean(opts?.capture);
    const list = this._listeners.get(type) || [];
    if (!list.some((it) => it.fn === fn && it.capture === capture)) {
      list.push({ fn, capture });
      this._listeners.set(type, list);
    }
  }

  removeEventListener(type: string, fn: any, opts?: boolean | { capture?: boolean }) {
    const capture = typeof opts === 'boolean' ? opts : Boolean(opts?.capture);
    const list = this._listeners.get(type);
    if (!list) return;
    this._listeners.set(
      type,
      list.filter((it) => !(it.fn === fn && it.capture === capture))
    );
  }

  dispatchEvent(ev: MiniEvent): boolean {
    ev.target = this;
    const path: MiniNode[] = [];
    let cur: MiniNode | null = this;
    while (cur) {
      path.push(cur);
      cur = cur.parentNode;
    }
    if (this.ownerDocument && path[path.length - 1] !== this.ownerDocument) {
      path.push(this.ownerDocument);
    }
    const winTarget: any = typeof window !== 'undefined' ? window : null;

    // Capture phase (window -> document -> ... -> target)
    ev.eventPhase = 1;
    if (winTarget && typeof winTarget._invokeListeners === 'function') {
      winTarget._invokeListeners(ev, true);
    }
    for (let i = path.length - 1; i >= 0 && !ev.cancelBubble; i--) {
      path[i]._invokeListeners(ev, true);
    }

    // Target + Bubble phase
    if (!ev.cancelBubble) {
      ev.eventPhase = 2;
      this._invokeListeners(ev, false);
      if (ev.bubbles && !ev.cancelBubble) {
        ev.eventPhase = 3;
        for (let i = 1; i < path.length && !ev.cancelBubble; i++) {
          path[i]._invokeListeners(ev, false);
        }
        if (!ev.cancelBubble && winTarget && typeof winTarget._invokeListeners === 'function') {
          winTarget._invokeListeners(ev, false);
        }
      }
    }

    ev.currentTarget = null;
    ev.eventPhase = 0;
    return !ev.defaultPrevented;
  }

  _invokeListeners(ev: MiniEvent, capture: boolean) {
    const list = this._listeners.get(ev.type);
    if (!list || list.length === 0) return;
    ev.currentTarget = this;
    for (const entry of [...list]) {
      if (entry.capture !== capture) continue;
      entry.fn.call(this, ev);
      if (ev.immediateStop) break;
    }
  }
}

export class MiniText extends MiniNode {
  _data: string;

  constructor(data: string, ownerDocument: MiniDocument | null) {
    super(MiniNode.TEXT_NODE, '#text', ownerDocument);
    this._data = data == null ? '' : String(data);
  }

  get data(): string {
    return this._data;
  }
  set data(v: string) {
    this._data = v == null ? '' : String(v);
  }

  get nodeValue(): string {
    return this._data;
  }
  set nodeValue(v: string) {
    this._data = v == null ? '' : String(v);
  }

  override get textContent(): string {
    return this._data;
  }
  override set textContent(v: string) {
    this._data = v == null ? '' : String(v);
  }
}

export class MiniComment extends MiniNode {
  data: string;

  constructor(data: string, ownerDocument: MiniDocument | null) {
    super(MiniNode.COMMENT_NODE, '#comment', ownerDocument);
    this.data = data == null ? '' : String(data);
  }

  override get textContent(): string {
    return '';
  }
  override set textContent(_v: string) {}
}

export class MiniElement extends MiniNode {
  tagName: string;
  namespaceURI = 'http://www.w3.org/1999/xhtml';
  oninput: any = null;
  onchange: any = null;
  onclick: any = null;
  onsubmit: any = null;
  onkeydown: any = null;
  onkeyup: any = null;
  _attrs: Map<string, string> = new Map();
  style: Record<string, any>;
  scrollTop = 0;
  scrollHeight = 100;
  clientHeight = 100;
  selectionStart: number | null = 0;
  selectionEnd: number | null = 0;
  _focused = false;

  constructor(tagName: string, ownerDocument: MiniDocument | null, ns?: string) {
    const upper = ns ? tagName : tagName.toUpperCase();
    super(MiniNode.ELEMENT_NODE, upper, ownerDocument);
    this.tagName = upper;
    if (ns) this.namespaceURI = ns;
    const styleStore: Record<string, string> = {};
    this.style = new Proxy(styleStore, {
      get(target, prop) {
        if (prop === 'setProperty') {
          return (k: string, v: string) => {
            target[k] = v == null ? '' : String(v);
          };
        }
        if (prop === 'getPropertyValue') {
          return (k: string) => target[k] ?? '';
        }
        if (prop === 'removeProperty') {
          return (k: string) => {
            delete target[k];
          };
        }
        if (prop === 'cssText') {
          return '';
        }
        return target[String(prop)] ?? '';
      },
      set(target, prop, val) {
        target[String(prop)] = val == null ? '' : String(val);
        return true;
      },
    });
  }

  get children(): MiniElement[] {
    return this.childNodes.filter(
      (c): c is MiniElement => c.nodeType === MiniNode.ELEMENT_NODE
    );
  }

  get id(): string {
    return this._attrs.get('id') || '';
  }
  set id(v: string) {
    this._attrs.set('id', String(v ?? ''));
  }

  get className(): string {
    return this._attrs.get('class') || '';
  }
  set className(v: string) {
    this._attrs.set('class', String(v ?? ''));
  }

  get classList() {
    const read = () => (this.className ? this.className.split(/\s+/).filter(Boolean) : []);
    return {
      contains: (c: string) => read().includes(c),
      add: (...cs: string[]) => {
        const set = new Set(read());
        cs.forEach((c) => c && set.add(c));
        this.className = Array.from(set).join(' ');
      },
      remove: (...cs: string[]) => {
        const drop = new Set(cs);
        this.className = read()
          .filter((c) => !drop.has(c))
          .join(' ');
      },
      toggle: (c: string, force?: boolean) => {
        const set = new Set(read());
        const next = force !== undefined ? force : !set.has(c);
        if (next) set.add(c);
        else set.delete(c);
        this.className = Array.from(set).join(' ');
        return next;
      },
    };
  }

  get disabled(): boolean {
    return this._attrs.has('disabled');
  }
  set disabled(v: boolean) {
    if (v) this._attrs.set('disabled', '');
    else this._attrs.delete('disabled');
  }

  get readOnly(): boolean {
    return this._attrs.has('readonly');
  }
  set readOnly(v: boolean) {
    if (v) this._attrs.set('readonly', '');
    else this._attrs.delete('readonly');
  }

  get placeholder(): string {
    return this._attrs.get('placeholder') || '';
  }
  set placeholder(v: string) {
    this._attrs.set('placeholder', String(v ?? ''));
  }

  get title(): string {
    return this._attrs.get('title') || '';
  }
  set title(v: string) {
    this._attrs.set('title', String(v ?? ''));
  }

  get type(): string {
    return this._attrs.get('type') || '';
  }
  set type(v: string) {
    this._attrs.set('type', String(v ?? ''));
  }

  getAttribute(name: string): string | null {
    return this._attrs.get(name.toLowerCase()) ?? null;
  }

  setAttribute(name: string, val: any) {
    this._attrs.set(name.toLowerCase(), String(val ?? ''));
  }

  removeAttribute(name: string) {
    this._attrs.delete(name.toLowerCase());
  }

  hasAttribute(name: string): boolean {
    return this._attrs.has(name.toLowerCase());
  }

  setAttributeNS(_ns: string | null, name: string, val: any) {
    this.setAttribute(name, val);
  }

  removeAttributeNS(_ns: string | null, name: string) {
    this.removeAttribute(name);
  }

  get innerHTML(): string {
    return this.textContent;
  }
  set innerHTML(val: string) {
    if (!val) {
      for (const c of this.childNodes) c.parentNode = null;
      this.childNodes = [];
    } else {
      this.textContent = String(val);
    }
  }

  scrollTo(opts?: number | { top?: number }) {
    if (typeof opts === 'number') this.scrollTop = opts;
    else if (opts && typeof opts.top === 'number') this.scrollTop = opts.top;
  }

  setSelectionRange(start: number, end: number) {
    this.selectionStart = start;
    this.selectionEnd = end;
  }

  focus() {
    this._focused = true;
    if (this.ownerDocument) {
      this.ownerDocument.activeElement = this;
    }
  }

  blur() {
    this._focused = false;
    if (this.ownerDocument && this.ownerDocument.activeElement === this) {
      this.ownerDocument.activeElement = this.ownerDocument.body;
    }
  }

  click() {
    if (this.disabled) return;
    const clickEv = new MiniMouseEvent('click', { bubbles: true, cancelable: true });
    this.dispatchEvent(clickEv);
    if (!clickEv.defaultPrevented && this.tagName === 'BUTTON') {
      const btnType = (this.getAttribute('type') || 'submit').toLowerCase();
      if (btnType === 'submit') {
        let cur: MiniNode | null = this.parentNode;
        while (cur) {
          if (cur instanceof MiniElement && cur.tagName === 'FORM') {
            cur.dispatchEvent(new MiniEvent('submit', { bubbles: true, cancelable: true }));
            break;
          }
          cur = cur.parentNode;
        }
      }
    }
  }
}

export class MiniHTMLInputElement extends MiniElement {
  _value = '';
  _checked = false;
  files: any = null;

  get value(): string {
    return this._value;
  }
  set value(v: string) {
    this._value = v == null ? '' : String(v);
  }

  get checked(): boolean {
    return this._checked;
  }
  set checked(v: boolean) {
    this._checked = Boolean(v);
  }

  override setAttribute(name: string, val: any) {
    super.setAttribute(name, val);
    if (name.toLowerCase() === 'value') {
      this._value = String(val ?? '');
    }
  }
}

export class MiniHTMLTextAreaElement extends MiniElement {
  _value = '';

  get value(): string {
    return this._value;
  }
  set value(v: string) {
    this._value = v == null ? '' : String(v);
  }

  override setAttribute(name: string, val: any) {
    super.setAttribute(name, val);
    if (name.toLowerCase() === 'value') {
      this._value = String(val ?? '');
    }
  }
}

export class MiniHTMLOptionElement extends MiniElement {
  selected = false;

  get value(): string {
    return this._attrs.get('value') ?? this.textContent;
  }
  set value(v: string) {
    this._attrs.set('value', v == null ? '' : String(v));
  }
}

export class MiniHTMLSelectElement extends MiniElement {
  _value = '';

  get value(): string {
    return this._value;
  }
  set value(v: string) {
    this._value = v == null ? '' : String(v);
    for (const child of this.childNodes) {
      if (child instanceof MiniHTMLOptionElement) {
        child.selected = child.value === this._value;
      }
    }
  }

  get options(): MiniHTMLOptionElement[] {
    return this.childNodes.filter(
      (c): c is MiniHTMLOptionElement => c instanceof MiniHTMLOptionElement
    );
  }
}

export class MiniHTMLFormElement extends MiniElement {}
export class MiniHTMLButtonElement extends MiniElement {}
export class MiniHTMLIFrameElement extends MiniElement {}

export class MiniDocument extends MiniNode {
  oninput: any = null;
  onchange: any = null;
  onclick: any = null;
  onsubmit: any = null;
  onkeydown: any = null;
  onkeyup: any = null;
  documentElement: MiniElement;
  head: MiniElement;
  body: MiniElement;
  activeElement: MiniElement | null = null;
  visibilityState: 'visible' | 'hidden' = 'visible';

  constructor() {
    super(MiniNode.DOCUMENT_NODE, '#document', null);
    this.ownerDocument = this;
    this.documentElement = new MiniElement('html', this);
    this.head = new MiniElement('head', this);
    this.body = new MiniElement('body', this);
    this.documentElement.parentNode = this;
    this.childNodes.push(this.documentElement);
    this.documentElement.appendChild(this.head);
    this.documentElement.appendChild(this.body);
    this.activeElement = this.body;
  }

  createElement(tag: string): MiniElement {
    const lower = tag.toLowerCase();
    if (lower === 'input') return new MiniHTMLInputElement(lower, this);
    if (lower === 'textarea') return new MiniHTMLTextAreaElement(lower, this);
    if (lower === 'select') return new MiniHTMLSelectElement(lower, this);
    if (lower === 'option') return new MiniHTMLOptionElement(lower, this);
    if (lower === 'form') return new MiniHTMLFormElement(lower, this);
    if (lower === 'button') return new MiniHTMLButtonElement(lower, this);
    return new MiniElement(lower, this);
  }

  createElementNS(ns: string, tag: string): MiniElement {
    return new MiniElement(tag, this, ns);
  }

  createTextNode(text: string): MiniText {
    return new MiniText(text, this);
  }

  createComment(text: string): MiniComment {
    return new MiniComment(text, this);
  }
}

class MiniStorage {
  private map = new Map<string, string>();
  getItem(k: string) {
    return this.map.has(k) ? this.map.get(k)! : null;
  }
  setItem(k: string, v: string) {
    this.map.set(k, String(v));
  }
  removeItem(k: string) {
    this.map.delete(k);
  }
  clear() {
    this.map.clear();
  }
}

export function installMiniDom() {
  const g = globalThis as any;
  const doc = new MiniDocument();
  const winListeners = new Map<string, ListenerEntry[]>();
  const storage = new MiniStorage();
  let blobSeq = 1;

  g.IS_REACT_ACT_ENVIRONMENT = true;
  g.document = doc;
  g.Node = MiniNode;
  g.Element = MiniElement;
  g.HTMLElement = MiniElement;
  g.Text = MiniText;
  g.Comment = MiniComment;
  g.HTMLInputElement = MiniHTMLInputElement;
  g.HTMLTextAreaElement = MiniHTMLTextAreaElement;
  g.HTMLSelectElement = MiniHTMLSelectElement;
  g.HTMLOptionElement = MiniHTMLOptionElement;
  g.HTMLFormElement = MiniHTMLFormElement;
  g.HTMLButtonElement = MiniHTMLButtonElement;
  g.HTMLIFrameElement = MiniHTMLIFrameElement;
  g.SVGElement = MiniElement;
  g.Document = MiniDocument;
  g.Event = MiniEvent;
  g.MouseEvent = MiniMouseEvent;
  g.KeyboardEvent = MiniKeyboardEvent;
  g.localStorage = storage;
  g.sessionStorage = new MiniStorage();

  if (typeof g.URL === 'function') {
    g.URL.createObjectURL = () => `blob:sealo-test-${blobSeq++}`;
    g.URL.revokeObjectURL = () => {};
  }

  if (!g.navigator) {
    g.navigator = {};
  }
  try {
    Object.defineProperty(g.navigator, 'clipboard', {
      configurable: true,
      value: { writeText: async () => {} },
    });
  } catch {
    // ignore if non-configurable
  }

  const win: any = {
    document: doc,
    location: { origin: 'http://127.0.0.1:8080', pathname: '/', protocol: 'http:', host: '127.0.0.1:8080' },
    navigator: g.navigator,
    localStorage: storage,
    innerWidth: 1440,
    innerHeight: 900,
    setTimeout: g.setTimeout.bind(g),
    clearTimeout: g.clearTimeout.bind(g),
    setInterval: g.setInterval.bind(g),
    clearInterval: g.clearInterval.bind(g),
    requestAnimationFrame: (cb: (ts: number) => void) => g.setTimeout(() => cb(Date.now()), 0),
    cancelAnimationFrame: (id: number) => g.clearTimeout(id),
    HTMLElement: MiniElement,
    HTMLInputElement: MiniHTMLInputElement,
    HTMLTextAreaElement: MiniHTMLTextAreaElement,
    HTMLSelectElement: MiniHTMLSelectElement,
    HTMLOptionElement: MiniHTMLOptionElement,
    HTMLFormElement: MiniHTMLFormElement,
    HTMLButtonElement: MiniHTMLButtonElement,
    HTMLIFrameElement: MiniHTMLIFrameElement,
    SVGElement: MiniElement,
    Document: MiniDocument,
    Event: MiniEvent,
    MouseEvent: MiniMouseEvent,
    KeyboardEvent: MiniKeyboardEvent,
    addEventListener(type: string, fn: any, opts?: boolean | { capture?: boolean }) {
      if (typeof fn !== 'function') return;
      const capture = typeof opts === 'boolean' ? opts : Boolean(opts?.capture);
      const list = winListeners.get(type) || [];
      if (!list.some((it) => it.fn === fn && it.capture === capture)) {
        list.push({ fn, capture });
        winListeners.set(type, list);
      }
    },
    removeEventListener(type: string, fn: any, opts?: boolean | { capture?: boolean }) {
      const capture = typeof opts === 'boolean' ? opts : Boolean(opts?.capture);
      const list = winListeners.get(type);
      if (!list) return;
      winListeners.set(
        type,
        list.filter((it) => !(it.fn === fn && it.capture === capture))
      );
    },
    _invokeListeners(ev: MiniEvent, capture: boolean) {
      const list = winListeners.get(ev.type);
      if (!list || list.length === 0) return;
      ev.currentTarget = win;
      for (const entry of [...list]) {
        if (entry.capture !== capture) continue;
        entry.fn.call(win, ev);
        if (ev.immediateStop) break;
      }
    },
  };
  win.window = win;
  win.self = win;
  g.window = win;
  g.self = win;
  return { doc, win };
}

export const domEnv = installMiniDom();

export function findElements(
  root: MiniNode,
  predicate: (el: MiniElement) => boolean
): MiniElement[] {
  const out: MiniElement[] = [];
  const walk = (n: MiniNode) => {
    if (n instanceof MiniElement && predicate(n)) {
      out.push(n);
    }
    for (const child of n.childNodes) {
      walk(child);
    }
  };
  walk(root);
  return out;
}

export function findByText(root: MiniNode, needle: string, tagName?: string): MiniElement[] {
  return findElements(
    root,
    (el) =>
      (!tagName || el.tagName === tagName.toUpperCase()) &&
      el.textContent.includes(needle)
  );
}

export function setInputValue(
  el: MiniHTMLInputElement | MiniHTMLTextAreaElement,
  nextValue: string
) {
  const proto =
    el instanceof MiniHTMLTextAreaElement
      ? MiniHTMLTextAreaElement.prototype
      : MiniHTMLInputElement.prototype;
  const desc = Object.getOwnPropertyDescriptor(proto, 'value');
  if (desc?.set) {
    desc.set.call(el, nextValue);
  } else {
    el.value = nextValue;
  }
  el.dispatchEvent(new MiniEvent('input', { bubbles: true, cancelable: true }));
}

export function setSelectValue(el: MiniHTMLSelectElement, nextValue: string) {
  const desc = Object.getOwnPropertyDescriptor(MiniHTMLSelectElement.prototype, 'value');
  if (desc?.set) {
    desc.set.call(el, nextValue);
  } else {
    el.value = nextValue;
  }
  el.dispatchEvent(new MiniEvent('change', { bubbles: true, cancelable: true }));
}
