import { useId } from 'react';

export type SegmentedOption<T extends string | number> = {
  readonly value: T;
  readonly label: string;
};

type MacSettingsSegmentedProps<T extends string | number> = {
  label: string;
  value: T;
  options: readonly SegmentedOption<T>[];
  disabled: boolean;
  onChange: (value: T) => void;
};

export function MacSettingsSegmented<T extends string | number>({
  label,
  value,
  options,
  disabled,
  onChange
}: MacSettingsSegmentedProps<T>) {
  const labelId = useId();
  const activeIndex = Math.max(
    0,
    options.findIndex((option) => option.value === value)
  );
  const isRefresh = options.length > 2;
  const tone = disabled
    ? 'locked'
    : isRefresh
      ? value === 0
        ? 'neutral'
        : 'indigo'
      : 'purple';

  function moveBy(delta: number) {
    if (disabled || !options.length) return;
    const next = options[(activeIndex + delta + options.length) % options.length];
    if (next && next.value !== value) onChange(next.value);
  }

  return (
    <div className="field settings-control-field mac-seg-field">
      <span id={labelId}>{label}</span>
      <div
        className={`mac-seg-control is-tone-${tone}${disabled ? ' is-disabled' : ''}`}
        role="radiogroup"
        aria-labelledby={labelId}
        aria-disabled={disabled || undefined}
        style={
          {
            '--seg-count': options.length,
            '--seg-index': activeIndex
          } as React.CSSProperties
        }
        onKeyDown={(event) => {
          if (event.key === 'ArrowRight' || event.key === 'ArrowDown') {
            event.preventDefault();
            moveBy(1);
          } else if (event.key === 'ArrowLeft' || event.key === 'ArrowUp') {
            event.preventDefault();
            moveBy(-1);
          }
        }}
      >
        <span className="mac-seg-thumb" aria-hidden="true" />
        {options.map((option) => {
          const active = option.value === value;
          return (
            <button
              key={String(option.value)}
              type="button"
              role="radio"
              aria-checked={active}
              className={`mac-seg-option${active ? ' is-active' : ''}`}
              disabled={disabled}
              tabIndex={active ? 0 : -1}
              onClick={() => {
                if (!disabled && !active) onChange(option.value);
              }}
            >
              {option.label}
            </button>
          );
        })}
      </div>
    </div>
  );
}

type MacTunSegmentedProps = {
  checked: boolean;
  disabled: boolean;
  onChange: (checked: boolean) => void;
};

export function MacTunSegmented({ checked, disabled, onChange }: MacTunSegmentedProps) {
  const labelId = useId();
  const activeIndex = checked ? 1 : 0;
  const tone = disabled ? 'locked' : checked ? 'emerald' : 'neutral';

  function toggle(next: boolean) {
    if (!disabled && next !== checked) onChange(next);
  }

  return (
    <div className="field settings-control-field mac-seg-field">
      <span id={labelId}>TUN 虚拟网卡</span>
      <div
        className={`mac-seg-control mac-tun-control is-tone-${tone}${disabled ? ' is-disabled' : ''}`}
        role="radiogroup"
        aria-labelledby={labelId}
        aria-disabled={disabled || undefined}
        style={
          {
            '--seg-count': 2,
            '--seg-index': activeIndex
          } as React.CSSProperties
        }
        onKeyDown={(event) => {
          if (event.key === 'ArrowRight' || event.key === 'ArrowLeft') {
            event.preventDefault();
            toggle(!checked);
          }
        }}
      >
        <span className="mac-seg-thumb" aria-hidden="true" />
        <button
          type="button"
          role="radio"
          aria-checked={!checked}
          className={`mac-seg-option${!checked ? ' is-active' : ''}`}
          disabled={disabled}
          tabIndex={!checked ? 0 : -1}
          onClick={() => toggle(false)}
        >
          待用
        </button>
        <button
          type="button"
          role="radio"
          aria-checked={checked}
          className={`mac-seg-option${checked ? ' is-active' : ''}`}
          disabled={disabled}
          tabIndex={checked ? 0 : -1}
          onClick={() => toggle(true)}
        >
          严格路由
        </button>
      </div>
    </div>
  );
}
