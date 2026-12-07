// Небольшие помощники для построения DOM без innerHTML (данные всегда идут через textContent).

export function h(tag, props = {}, ...kids) {
  const e = document.createElement(tag);
  for (const k of kids.flat(Infinity)) {
    if (k == null || k === false) continue;
    e.append(k.nodeType ? k : document.createTextNode(String(k)));
  }
  for (const [k, v] of Object.entries(props)) {
    if (v == null || v === false) continue;
    if (k === 'class') e.className = v;
    else if (k.startsWith('on') && typeof v === 'function') e.addEventListener(k.slice(2), v);
    else if (k === 'value' || k === 'selected' || k === 'checked' || k === 'disabled' || k === 'hidden' || k === 'required') e[k] = v;
    else e.setAttribute(k, v === true ? '' : v);
  }
  return e;
}

let toastTimer;
export function toast(message, isError = false) {
  document.querySelector('.toast')?.remove();
  clearTimeout(toastTimer);
  const t = h('div', { class: `toast${isError ? ' error' : ''}`, role: isError ? 'alert' : 'status' }, message);
  document.body.append(t);
  toastTimer = setTimeout(() => t.remove(), isError ? 8000 : 4000);
}

export function fmtDate(s) {
  if (!s) return '—';
  return new Date(s).toLocaleString('ru-RU', { dateStyle: 'medium', timeStyle: 'short' });
}

/** Модальная форма. Возвращает Promise<boolean>: true — сохранено. */
export function formDialog({ title, fields, initial = {}, submitLabel = 'Сохранить', onSubmit }) {
  return new Promise((resolve) => {
    const inputs = {};
    const err = h('p', { class: 'form-error', role: 'alert' });
    const rows = fields.map((f, i) => {
      const id = `f-${f.name}-${i}`;
      const attrs = { id, name: f.name, required: !!f.required, maxlength: f.maxlength, min: f.min, step: f.step };
      const input = f.type === 'textarea' ? h('textarea', attrs) : h('input', { ...attrs, type: f.type || 'text' });
      input.value = initial[f.name] ?? '';
      inputs[f.name] = { input, type: f.type };
      return h('div', { class: 'field' }, h('label', { for: id }, f.label), input, f.hint ? h('span', { class: 'hint' }, f.hint) : null);
    });
    const submit = h('button', { class: 'btn btn-primary', type: 'submit' }, submitLabel);
    const cancel = h('button', { class: 'btn', type: 'button' }, 'Отмена');
    const form = h('form', {}, h('h2', {}, title), ...rows, err, h('div', { class: 'dlg-actions' }, cancel, submit));
    const dlg = h('dialog', { class: 'dlg' }, form);
    let done = false;
    const finish = (ok) => { if (!done) { done = true; resolve(ok); } };

    cancel.addEventListener('click', () => dlg.close());
    dlg.addEventListener('close', () => { dlg.remove(); finish(false); });
    form.addEventListener('submit', async (ev) => {
      ev.preventDefault();
      const values = {};
      for (const [name, { input, type }] of Object.entries(inputs)) values[name] = type === 'number' ? Number(input.value) : input.value;
      submit.disabled = true; err.textContent = '';
      try {
        await onSubmit(values);
        finish(true);
        dlg.close();
      } catch (e) {
        err.textContent = e.message || 'Ошибка';
        submit.disabled = false;
      }
    });
    document.body.append(dlg);
    dlg.showModal();
    Object.values(inputs)[0]?.input.focus();
  });
}

export function confirmDialog(title, text = '') {
  return new Promise((resolve) => {
    const yes = h('button', { class: 'btn btn-danger', type: 'button' }, 'Удалить');
    const no = h('button', { class: 'btn', type: 'button' }, 'Отмена');
    const dlg = h('dialog', { class: 'dlg' }, h('h2', {}, title), text ? h('p', {}, text) : null, h('div', { class: 'dlg-actions' }, no, yes));
    let result = false;
    yes.addEventListener('click', () => { result = true; dlg.close(); });
    no.addEventListener('click', () => dlg.close());
    dlg.addEventListener('close', () => { dlg.remove(); resolve(result); });
    document.body.append(dlg);
    dlg.showModal();
    no.focus();
  });
}
