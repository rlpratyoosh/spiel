import { el } from "../dom.js";

function normalizeValues(schema, rawValues) {
  const out = {};
  for (const field of schema || []) {
    if (rawValues && Object.prototype.hasOwnProperty.call(rawValues, field.key)) {
      out[field.key] = rawValues[field.key];
    } else {
      out[field.key] = field.default;
    }
  }
  return out;
}

export function renderConfigForm({ schema = [], values = {}, disabled = false, onChange }) {
  const current = normalizeValues(schema, values);
  const form = el("div", { class: "config-form" });

  if (!Array.isArray(schema) || schema.length === 0) {
    form.appendChild(el("p", { class: "muted" }, "Standard rules apply."));
    return form;
  }

  const emitChange = () => {
    if (typeof onChange === "function") {
      onChange({ ...current });
    }
  };

  for (const field of schema) {
    const fieldId = `cfg-${field.key}`;
    const desc = field.description
      ? el("p", { class: "form-field__desc" }, field.description)
      : null;

    if (field.type === "bool" || field.type === "boolean") {
      const input = el("input", {
        id: fieldId,
        class: "config-toggle__input",
        type: "checkbox",
        checked: Boolean(current[field.key]),
        disabled,
        onChange: () => {
          current[field.key] = input.checked;
          emitChange();
        },
      });
      form.appendChild(
        el("div", { class: "form-field" },
          el("label", { class: "config-toggle", for: fieldId },
            el("span", { class: "form-field__label" }, field.label || field.key),
            input,
          ),
          desc,
        ),
      );
      continue;
    }

    if (field.type === "select" && Array.isArray(field.options)) {
      const select = el("select", {
        id: fieldId,
        class: "select",
        disabled,
        onChange: () => {
          current[field.key] = select.value;
          emitChange();
        },
      },
        field.options.map((opt) =>
          el("option", {
            value: opt.value,
            selected: String(current[field.key]) === String(opt.value),
          }, opt.label || opt.value),
        ),
      );
      form.appendChild(
        el("div", { class: "form-field" },
          el("label", { class: "form-field__label", for: fieldId }, field.label || field.key),
          select,
          desc,
        ),
      );
      continue;
    }

    // Default / int / number input
    const input = el("input", {
      id: fieldId,
      class: "input tabular-nums",
      type: "number",
      value: current[field.key] != null ? String(current[field.key]) : "",
      min: field.min != null ? String(field.min) : undefined,
      max: field.max != null ? String(field.max) : undefined,
      disabled,
      onChange: () => {
        const parsed = Number.parseInt(input.value, 10);
        if (Number.isNaN(parsed)) return;
        let next = parsed;
        if (field.min != null && next < field.min) next = field.min;
        if (field.max != null && next > field.max) next = field.max;
        if (field.key === "round_seconds" && field.min === 0 && field.max === 600 && next > 0 && next < 60) {
          next = next < 30 ? 0 : 60;
        }
        input.value = String(next);
        current[field.key] = next;
        emitChange();
      },
    });
    form.appendChild(
      el("div", { class: "form-field" },
        el("label", { class: "form-field__label", for: fieldId }, field.label || field.key),
        input,
        desc,
      ),
    );
  }

  return form;
}
