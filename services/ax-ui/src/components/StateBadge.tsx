import {
  IconCheck,
  IconClock,
  IconPlayerPause,
  IconPlayerPlay,
  IconRefresh,
  IconX,
} from '@tabler/icons-solidjs';
import type { VisualStateSpec } from '../state';

export function StateIcon(props: { spec: VisualStateSpec; size?: number }) {
  const size = () => props.size ?? 14;
  return (
    <span style={{ color: props.spec.colorVar, display: 'inline-flex', 'align-items': 'center' }}>
      {props.spec.icon === 'player-play' && <IconPlayerPlay size={size()} />}
      {props.spec.icon === 'player-pause' && <IconPlayerPause size={size()} />}
      {props.spec.icon === 'refresh' && <IconRefresh size={size()} />}
      {props.spec.icon === 'check' && <IconCheck size={size()} />}
      {props.spec.icon === 'x' && <IconX size={size()} />}
      {props.spec.icon === 'clock' && <IconClock size={size()} />}
    </span>
  );
}

export function StateBadge(props: { spec: VisualStateSpec }) {
  return (
    <span
      class="state-pill"
      style={{
        border: `${props.spec.borderWidth} ${props.spec.borderStyle} ${props.spec.colorVar}`,
      }}
    >
      <StateIcon spec={props.spec} size={13} />
      <span>{props.spec.label}</span>
    </span>
  );
}
