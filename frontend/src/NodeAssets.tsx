import { useState } from 'react';
import { Alert, Button, Card, Form, Input, InputNumber, Modal, Progress, Select, Space, Tag, Typography, message } from 'antd';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { apiRequest, formatBytes } from './api';
import { useI18n } from './i18n';

interface AssetConfig {
  region: string;
  provider: string;
  tags: string[];
  currency: string;
  cycle: '' | 'monthly' | 'quarterly' | 'semiannual' | 'yearly' | 'once';
  renewalDate: string;
  remindDays: number;
  direction: 'both' | 'upload' | 'download';
}
interface Asset extends AssetConfig {
  nodeId: number;
  costCents: number;
  monthlyBytes: number;
  month: string;
  used: number;
  upload: number;
  download: number;
}
type Fields = AssetConfig & { price: number; quota: number };
const GiB = 2 ** 30;
const key = ['node-assets'];

export function useNodeAssets() {
  return useQuery({
    queryKey: key,
    queryFn: () => apiRequest<Asset[]>('/api/node-assets'),
    select: (rows) => new Map(rows.map((asset) => [asset.nodeId, asset])),
    refetchInterval: 30_000,
  });
}

export function AssetSummary({ asset }: { asset?: Asset }) {
  if (!asset || !(asset.region || asset.provider || asset.tags.length)) return null;
  return <Space size={[4, 4]} wrap style={{ overflowWrap: 'anywhere' }}>
    {asset.region && <Tag color="blue">{asset.region}</Tag>}
    {asset.provider && <Tag>{asset.provider}</Tag>}
    {asset.tags.map((tag) => <Tag key={tag} style={{ whiteSpace: 'normal' }}>{tag}</Tag>)}
  </Space>;
}

export function NodeAssetCard({ asset, failed }: { asset?: Asset; failed: boolean }) {
  const { tx } = useI18n();
  const [open, setOpen] = useState(false);
  const [form] = Form.useForm<Fields>();
  const qc = useQueryClient();
  const save = useMutation({
    mutationFn: ({ price, quota, ...config }: Fields) => apiRequest<boolean>(`/api/nodes/${asset!.nodeId}/asset`, {
      method: 'PUT', body: JSON.stringify({ ...config, costCents: Math.round(price * 100), monthlyBytes: Math.round(quota * GiB) }),
    }),
    onSuccess: () => {
      setOpen(false);
      qc.invalidateQueries({ queryKey: key });
      qc.invalidateQueries({ queryKey: ['overview-tasks'] });
      message.success(tx('服务器资产已保存', 'Asset saved'));
    },
    onError: (error: Error) => message.error(error.message),
  });
  if (failed && !asset) return <Alert type="error" title={tx('资产加载失败', 'Failed to load assets')} />;
  if (!asset) return <Card loading size="small" />;
  const cycles = { '': tx('未设置', 'Unspecified'), monthly: tx('月付', 'Monthly'), quarterly: tx('季付', 'Quarterly'), semiannual: tx('半年付', 'Semiannual'), yearly: tx('年付', 'Yearly'), once: tx('一次性', 'One-time') };
  const directions = { both: tx('双向合计', 'Both directions'), upload: tx('仅上行', 'Upload only'), download: tx('仅下行', 'Download only') };
  const percent = asset.monthlyBytes ? asset.used / asset.monthlyBytes * 100 : 0;
  const due = Date.parse(asset.renewalDate);
  const renewalColor = due <= Date.now() ? 'error' : due <= Date.now() + asset.remindDays * 86400000 ? 'warning' : 'default';
  const edit = () => {
    form.setFieldsValue({ ...asset, price: asset.costCents / 100, quota: asset.monthlyBytes / GiB });
    setOpen(true);
  };
  return <Card size="small" className="mcui-card" title={tx('服务器资产', 'Server asset')}
    extra={<Button type="link" size="small" onClick={edit}>{tx('编辑资产', 'Edit asset')}</Button>}>
    <Space orientation="vertical" style={{ width: '100%' }}>
      <AssetSummary asset={asset} />
      <Space wrap>
        {asset.costCents > 0 && <strong>{asset.currency} {(asset.costCents / 100).toFixed(2)}</strong>}
        {asset.cycle && <Tag>{cycles[asset.cycle]}</Tag>}
        {asset.renewalDate && <Tag color={renewalColor}>{tx('续费', 'Renewal')} · {asset.renewalDate} UTC</Tag>}
      </Space>
      <Typography.Text type="secondary">{asset.month} UTC · ↑ {formatBytes(asset.upload)} · ↓ {formatBytes(asset.download)}</Typography.Text>
      <div>{directions[asset.direction]} · {formatBytes(asset.used)} / {asset.monthlyBytes ? formatBytes(asset.monthlyBytes) : tx('不限', 'Unlimited')}</div>
      {!!asset.monthlyBytes && <Progress size="small" percent={Math.min(100, percent)} format={() => `${percent.toFixed(1)}%`}
        strokeColor={percent >= 100 ? 'var(--mcui-danger)' : percent >= 80 ? 'var(--mcui-warning)' : 'var(--mcui-accent)'} />}
    </Space>
    <Modal title={tx('编辑服务器资产', 'Edit server asset')} open={open} forceRender width={680} confirmLoading={save.isPending}
      onCancel={() => setOpen(false)} onOk={() => form.submit()}>
      <Form form={form} layout="vertical" disabled={save.isPending} onFinish={(values) => save.mutate(values)}>
        <div className="mcui-form-grid-2">
          <Form.Item name="region" label={tx('地区', 'Region')}><Input maxLength={48} /></Form.Item>
          <Form.Item name="provider" label={tx('服务商', 'Provider')}><Input maxLength={80} /></Form.Item>
        </div>
        <Form.Item name="tags" label={tx('标签（最多 16 个）', 'Tags (up to 16)')}><Select mode="tags" maxCount={16} tokenSeparators={[',', '，']} /></Form.Item>
        <div className="mcui-form-grid-2">
          <Form.Item name="price" label={tx('每期费用', 'Cost per cycle')} rules={[{ required: true }]}><InputNumber min={0} max={999999999.99} precision={2} style={{ width: '100%' }} /></Form.Item>
          <Form.Item name="currency" label={tx('币种代码', 'Currency code')} rules={[{ required: true, pattern: /^[A-Za-z]{3}$/ }]}><Input maxLength={3} placeholder="USD" /></Form.Item>
          <Form.Item name="cycle" label={tx('付款周期', 'Billing cycle')}><Select options={Object.entries(cycles).map(([value, label]) => ({ value, label }))} /></Form.Item>
          <Form.Item name="renewalDate" label={tx('下次续费日（UTC，留空不提醒）', 'Renewal date (UTC, blank disables)')}><Input type="date" min="1971-01-01" max="9999-12-31" /></Form.Item>
          <Form.Item name="remindDays" label={tx('提前提醒天数', 'Reminder lead days')} rules={[{ required: true }]}><InputNumber min={0} max={90} precision={0} style={{ width: '100%' }} /></Form.Item>
          <Form.Item name="quota" label={tx('月流量额度（GiB，0 不限）', 'Monthly quota (GiB, 0 unlimited)')} rules={[{ required: true }]}><InputNumber min={0} max={4194304} precision={3} style={{ width: '100%' }} /></Form.Item>
          <Form.Item name="direction" label={tx('月流量统计方向', 'Traffic accounting')}><Select options={Object.entries(directions).map(([value, label]) => ({ value, label }))} /></Form.Item>
        </div>
        <Alert type="info" showIcon title={tx('按 UTC 自然月估算主机网卡增量，超过额度仅告警，不停机。', 'Estimated host traffic per UTC calendar month. Exceeding quota only alerts; it never stops the server.')}
          description={tx('续费后请手动更新日期。外部推送需在「设置 → 告警与 Bot」开启。', 'Update the date manually after renewal. Enable external reminders under Settings → Alerts & Bot.')} />
      </Form>
    </Modal>
  </Card>;
}
