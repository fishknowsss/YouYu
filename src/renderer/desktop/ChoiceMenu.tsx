import { useScrollRef } from './scrollbar';
import { NodeNameWithFlag } from '../components/FlagIcon';
import { useId, useLayoutEffect, useRef, useState } from 'react';

type Choice = { value: string; label: string; node?: boolean; disabled?: boolean };
type Props = {
  label: string;
  value: string;
  options: readonly Choice[];
  disabled?: boolean;
  className?: string;
  onChange: (value: string) => void;
};

const row = 32;
function choiceLabel(option: Choice) {
  return option.node ? <NodeNameWithFlag name={option.label} /> : <span>{option.label}</span>;
}

export function ChoiceMenu({ label, value, options, disabled, className = 'route-select', onChange }: Props) {
  const id = useId();
  const button = useRef<HTMLButtonElement>(null);
  const panel = useRef<HTMLDivElement>(null);
  const list = useRef<HTMLDivElement>(null);
  const choicesScroll = useScrollRef(list);
  const search = useRef<HTMLInputElement>(null);
  const [open, setOpen] = useState(false);
  const [query, setQuery] = useState('');
  const [active, setActive] = useState(0);
  const [start, setStart] = useState(0);
  const filterable = options.length > 12;
  const selected = options.find((item) => item.value === value);
  const filtered = query ? options.filter((item) => item.label.toLowerCase().includes(query.toLowerCase())) : options;
  const visible = open && !disabled;
  function close(focus = true) {
    setOpen(false);
    if (focus) button.current?.focus();
  }
  function show() {
    setQuery('');
    const index =
      selected && !selected.disabled ? options.indexOf(selected) : options.findIndex((item) => !item.disabled);
    setActive(Math.max(0, index));
    setStart(Math.max(0, index - 6));
    setOpen(true);
  }
  function choose(item?: Choice) {
    if (!item || item.disabled) return;
    close();
    if (item.value !== value) onChange(item.value);
  }

  useLayoutEffect(() => {
    if (disabled) setOpen(false);
    if (!visible) return;
    const el = panel.current!;
    const trigger = button.current!;
    const place = (event?: Event) => {
      if (event?.target instanceof Node && el.contains(event.target)) return;
      const rect = trigger.getBoundingClientRect();
      const below = innerHeight - rect.bottom - 14;
      const above = rect.top - 14;
      const upwards = below < Math.min(254, options.length * row + 12) && above > below;
      const max = Math.max(90, upwards ? above : below);
      const width = Math.min(innerWidth - 20, rect.width);
      Object.assign(el.style, {
        width: width + 'px',
        maxHeight: max + 'px',
        left: Math.max(10, Math.min(rect.left, innerWidth - width - 10)) + 'px',
        top: upwards ? 'auto' : rect.bottom + 5 + 'px',
        bottom: upwards ? innerHeight - rect.top + 5 + 'px' : 'auto',
        transformOrigin: upwards ? 'bottom' : 'top'
      });
    };
    place();
    el.showPopover?.();
    (search.current ?? list.current)?.focus({ preventScroll: true });
    const dismiss = (e: Event) => {
      if (!el.contains(e.target as Node) && !trigger.contains(e.target as Node)) setOpen(false);
    };
    const toggle = (e: Event) => {
      if ((e as ToggleEvent).newState === 'closed') setOpen(false);
    };
    el.addEventListener('beforetoggle', toggle);
    window.addEventListener('pointerdown', dismiss, true);
    window.addEventListener('focusin', dismiss, true);
    window.addEventListener('resize', place);
    window.addEventListener('scroll', place, true);
    return () => {
      el.removeEventListener('beforetoggle', toggle);
      window.removeEventListener('pointerdown', dismiss, true);
      window.removeEventListener('focusin', dismiss, true);
      window.removeEventListener('resize', place);
      window.removeEventListener('scroll', place, true);
    };
  }, [visible, disabled, filterable, options.length]);
  useLayoutEffect(() => {
    const el = list.current;
    if (!el) return;
    const y = active * row;
    if (y < el.scrollTop) el.scrollTop = y;
    else if (y + row > el.scrollTop + el.clientHeight) el.scrollTop = Math.max(0, y + row - el.clientHeight);
    setStart(Math.max(0, Math.floor(el.scrollTop / row) - 3));
  }, [active, visible, query]);

  function navigate(e: React.KeyboardEvent) {
    if (e.nativeEvent.isComposing) return;
    const key = e.key;
    if (key === 'Tab') {
      close();
      return;
    }
    if (
      !['Escape', 'Enter', 'ArrowDown', 'ArrowUp', 'Home', 'End', 'PageDown', 'PageUp'].includes(key) &&
      (filterable || key !== ' ')
    )
      return;
    e.stopPropagation();
    e.preventDefault();
    if (key === 'Escape') return close();
    if (key === 'Enter' || key === ' ') return choose(filtered[active]);
    const step = key === 'ArrowDown' || key === 'Home' || key === 'PageDown' ? 1 : -1;
    const last = filtered.length - 1;
    let next =
      key === 'Home'
        ? 0
        : key === 'End'
          ? last
          : key.startsWith('Page')
            ? Math.min(last, Math.max(0, active + 6 * step))
            : active + step;
    while (filtered[next]?.disabled) next += step;
    if (filtered[next]) setActive(next);
  }
  const first = filtered.length > 60 ? Math.min(start, filtered.length - 1) : 0;
  const items = filtered.length > 60 ? filtered.slice(first, first + 18) : filtered;
  const activeId = active >= first && active < first + items.length ? id + '-' + active : undefined;
  return (
    <>
      <button
        type="button"
        ref={button}
        className={'choice-trigger ' + className}
        aria-label={label}
        title={selected?.label}
        aria-haspopup="listbox"
        aria-expanded={visible}
        aria-controls={visible ? id : undefined}
        disabled={disabled}
        onPointerDown={(e) => {
          if (visible) e.preventDefault();
        }}
        onClick={() => (visible ? close() : show())}
        onKeyDown={(e) => {
          if (e.key === 'ArrowUp' || e.key === 'ArrowDown') {
            e.preventDefault();
            show();
          }
        }}
      >
        {selected ? choiceLabel(selected) : <span>{value}</span>}
        <svg width="12" height="12" viewBox="0 0 12 12" aria-hidden="true">
          <path
            d="m3 4.75 3 3 3-3"
            stroke="currentColor"
            fill="none"
            strokeWidth="1.4"
            strokeLinecap="round"
            strokeLinejoin="round"
          />
        </svg>
      </button>
      {visible && (
        <div
          ref={panel}
          popover="manual"
          className="choice-menu"
          onKeyDown={navigate}
          onPointerDown={(e) => e.stopPropagation()}
        >
          {filterable && (
            <input
              ref={search}
              role="combobox"
              aria-expanded="true"
              aria-controls={id}
              aria-activedescendant={activeId}
              aria-label={'搜索' + label}
              placeholder="搜索"
              value={query}
              onChange={(e) => {
                setQuery(e.target.value);
                setActive(0);
                setStart(0);
              }}
            />
          )}
          <div
            ref={choicesScroll}
            role="listbox"
            tabIndex={-1}
            id={id}
            aria-label={label}
            aria-activedescendant={activeId}
            onScroll={(e) => setStart(Math.max(0, Math.floor(e.currentTarget.scrollTop / row) - 3))}
          >
            <div style={{ paddingTop: first * row, paddingBottom: (filtered.length - first - items.length) * row }}>
              {!filtered.length && <span>没有匹配项</span>}
              {items.map((item, i) => (
                <button
                  type="button"
                  role="option"
                  id={id + '-' + (i + first)}
                  key={item.value}
                  tabIndex={-1}
                  disabled={item.disabled}
                  aria-selected={item.value === value}
                  aria-setsize={filtered.length}
                  aria-posinset={i + first + 1}
                  value={item.value}
                  title={item.label}
                  className={active === i + first ? 'highlighted' : ''}
                  onMouseDown={(e) => e.preventDefault()}
                  onClick={() => choose(item)}
                >
                  {choiceLabel(item)}
                  {item.value === value && (
                    <svg width="13" height="13" viewBox="0 0 14 14" aria-hidden="true">
                      <path
                        d="m2 7 3 3 7-7"
                        stroke="currentColor"
                        fill="none"
                        strokeWidth="1.6"
                        strokeLinecap="round"
                        strokeLinejoin="round"
                      />
                    </svg>
                  )}
                </button>
              ))}
            </div>
          </div>
        </div>
      )}
    </>
  );
}
