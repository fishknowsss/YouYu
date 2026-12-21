import { useId } from 'react';

function navigateOptions(event: React.KeyboardEvent<HTMLDivElement>, index: number, choose: (next: number) => void) {
  const group = event.currentTarget;
  if (group.getAttribute('aria-disabled') === 'true') return;
  const items = group.querySelectorAll<HTMLButtonElement>('button[role="radio"]');
  if (!items.length) return;
  const last = items.length - 1;
  const keys: Record<string, number> = {
    ArrowLeft: index ? index - 1 : last,
    ArrowUp: index ? index - 1 : last,
    ArrowRight: index === last ? 0 : index + 1,
    ArrowDown: index === last ? 0 : index + 1,
    Home: 0,
    End: last
  };
  const next = keys[event.key];
  if (typeof next !== 'number') return;
  event.preventDefault();
  items[next].focus();
  if (next !== index) choose(next);
}

export type SegmentedOption<T extends string | number> = {
  readonly value: T;
  readonly label: string;
};

type SettingsSegmentedProps<T extends string | number> = {
  label: string;
  value: T;
  options: readonly SegmentedOption<T>[];
  disabled: boolean;
  onChange: (value: T) => void;
  inline?: boolean;
  toneOverride?: 'purple' | 'indigo' | 'emerald' | 'neutral';
};

export function SettingsSegmented<T extends string | number>({
  label,
  value,
  options,
  disabled,
  onChange,
  inline = false,
  toneOverride
}: SettingsSegmentedProps<T>) {
  const labelId = useId();
  const activeIndex = Math.max(
    0,
    options.findIndex((option) => option.value === value)
  );
  const isRefresh = options.length > 2;
  const tone = disabled ? 'locked' : (toneOverride ?? (isRefresh ? (value === 0 ? 'neutral' : 'indigo') : 'purple'));

  const control = (
    <div
      className={`mac-seg-control is-tone-${tone}${inline ? ' is-inline' : ''}${disabled ? ' is-disabled' : ''}`}
      role="radiogroup"
      aria-labelledby={inline ? undefined : labelId}
      aria-label={inline ? label : undefined}
      aria-disabled={disabled || undefined}
      style={
        {
          '--seg-count': options.length,
          '--seg-index': activeIndex
        } as React.CSSProperties
      }
      onKeyDown={(event) => navigateOptions(event, activeIndex, (index) => onChange(options[index].value))}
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
  );

  if (inline) return control;

  return (
    <div className="field settings-control-field mac-seg-field">
      <span id={labelId}>{label}</span>
      {control}
    </div>
  );
}

type SettingsSwitchProps = {
  label: string;
  checked: boolean;
  disabled: boolean;
  onChange: (checked: boolean) => void;
};

export function SettingsSwitch({ label, checked, disabled, onChange }: SettingsSwitchProps) {
  return (
    <button
      type="button"
      role="switch"
      aria-checked={checked}
      aria-label={label}
      className={`settings-switch${checked ? ' is-on' : ''}`}
      disabled={disabled}
      onClick={() => {
        if (!disabled) onChange(!checked);
      }}
    >
      <span className="settings-switch-thumb" aria-hidden="true" />
    </button>
  );
}

type TunSegmentedProps = {
  checked: boolean;
  disabled: boolean;
  onChange: (checked: boolean) => void;
};

export function TunSegmented({ checked, disabled, onChange }: TunSegmentedProps) {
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
        onKeyDown={(event) => navigateOptions(event, activeIndex, (index) => toggle(index === 1))}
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
          关闭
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
