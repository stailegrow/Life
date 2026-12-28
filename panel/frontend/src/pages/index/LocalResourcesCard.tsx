import { useTranslation } from 'react-i18next';
import { Card, Tooltip } from 'antd';
import { EyeInvisibleOutlined, EyeOutlined } from '@ant-design/icons';

import { SizeFormatter, TimeFormatter } from '@/utils';
import { activateOnKey } from '@/utils/a11y';
import type { Status } from '@/models/status';
import './LocalResourcesCard.css';

interface LocalResourcesCardProps {
  status: Status;
  totalDisk: number;
  showIp: boolean;
  onToggleIp: () => void;
}

function UsageBar({ label, percent, detail }: { label: string; percent: number; detail: string }) {
  const pct = Math.max(0, Math.min(100, percent));
  const level = pct >= 90 ? 'crit' : pct >= 75 ? 'warn' : 'ok';
  return (
    <div className="res-usage">
      <div className="res-usage-head">
        <span className="ov-kicker">{label}</span>
        <span className="res-usage-pct">{pct.toFixed(1)}%</span>
      </div>
      <div className="res-track">
        <span className={`res-fill is-${level}`} style={{ width: `${pct}%` }} />
      </div>
      <div className="res-detail">{detail}</div>
    </div>
  );
}

// Disk, swap and host facts that the servers board above does not already show.
export default function LocalResourcesCard({
  status,
  totalDisk,
  showIp,
  onToggleIp,
}: LocalResourcesCardProps) {
  const { t } = useTranslation();
  const ips = [status.publicIP.ipv4, status.publicIP.ipv6]
    .filter((ip) => ip && ip !== 'N/A')
    .map(String);
  const ToggleIcon = showIp ? EyeOutlined : EyeInvisibleOutlined;

  return (
    <Card className="res-card" styles={{ body: { padding: 0 } }}>
      <div className="res-body">
        <UsageBar
          label={t('pages.index.storage')}
          percent={status.disk.percent}
          detail={`${SizeFormatter.sizeFormat(status.disk.current)} / ${SizeFormatter.sizeFormat(totalDisk)} · ${t('pages.index.free')} ${SizeFormatter.sizeFormat(Math.max(0, totalDisk - status.disk.current))}`}
        />
        <UsageBar
          label={t('pages.index.swap')}
          percent={status.swap.percent}
          detail={`${SizeFormatter.sizeFormat(status.swap.current)} / ${SizeFormatter.sizeFormat(status.swap.total)}`}
        />

        <dl className="res-facts">
          <dt>{t('pages.index.uptime')} OS</dt>
          <dd>{TimeFormatter.formatSecond(status.uptime)}</dd>
          <dt>{t('pages.index.uptime')} Xray</dt>
          <dd>{TimeFormatter.formatSecond(status.appStats.uptime)}</dd>
          <dt>
            {t('pages.index.panel')} · {t('pages.index.memory')}
          </dt>
          <dd>{SizeFormatter.sizeFormat(status.appStats.mem)}</dd>
          <dt>{t('pages.index.threads')}</dt>
          <dd>{status.appStats.threads}</dd>
          <dt className="res-ip-label">
            {t('pages.index.ipAddresses')}
            <Tooltip title={t('pages.index.toggleIpVisibility')}>
              <ToggleIcon
                className="ip-toggle-icon"
                role="button"
                tabIndex={0}
                aria-label={t('pages.index.toggleIpVisibility')}
                onClick={onToggleIp}
                onKeyDown={activateOnKey(onToggleIp)}
              />
            </Tooltip>
          </dt>
          <dd className={showIp ? 'res-ip' : 'res-ip is-hidden'}>
            {ips.length ? ips.map((ip) => <span key={ip}>{ip}</span>) : '—'}
          </dd>
        </dl>
      </div>
    </Card>
  );
}
