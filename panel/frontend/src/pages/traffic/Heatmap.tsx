import { useTranslation } from 'react-i18next';
import { Tooltip } from 'antd';

interface Props {
  cells: number[][];
}

const DAYS = ['mon', 'tue', 'wed', 'thu', 'fri', 'sat', 'sun'];

// Heatmap shows connections by weekday and hour; one hue, darker means busier.
export default function Heatmap({ cells }: Props) {
  const { t } = useTranslation();
  const max = Math.max(1, ...cells.flat());
  return (
    <div className="traffic-heatmap" role="table" aria-label={t('pages.traffic.heatmap')}>
      <span />
      {Array.from({ length: 24 }, (_, h) => (
        <span key={h} className="traffic-heatmap-hour" aria-hidden>
          {h % 3 === 0 ? h : ''}
        </span>
      ))}
      {cells.map((row, d) => (
        <div key={DAYS[d]} className="traffic-heatmap-row" role="row">
          <span className="traffic-heatmap-day">{t(`pages.traffic.days.${DAYS[d]}`)}</span>
          {row.map((n, h) => (
            <Tooltip
              key={h}
              title={t('pages.traffic.heatmapCell', {
                day: t(`pages.traffic.days.${DAYS[d]}`),
                from: String(h).padStart(2, '0'),
                to: String((h + 1) % 24).padStart(2, '0'),
                count: n.toLocaleString(),
              })}
            >
              <i
                role="cell"
                className="traffic-heatmap-cell"
                style={{ opacity: n ? 0.15 + (0.85 * n) / max : 1 }}
                data-empty={n ? undefined : ''}
              />
            </Tooltip>
          ))}
        </div>
      ))}
    </div>
  );
}
