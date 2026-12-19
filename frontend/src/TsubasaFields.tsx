import { Form, Input, InputNumber, Switch } from 'antd';
import { useI18n } from './i18n';

export function tsubasaSettings(values: Record<string, unknown> = {}) {
  return {
    tunAddr: typeof values.tunAddr === 'string' ? values.tunAddr.trim() : '10.9.0.1/24',
    portEnd: typeof values.portEnd === 'number' ? values.portEnd : 0,
    gateway: values.gateway !== false,
    streams: values.streams !== false,
    fec: values.fec !== false,
    harq: values.harq !== false,
    obfs: values.obfs !== false,
    maxRate: values.streams !== false && typeof values.maxRate === 'string' ? values.maxRate.trim() : '',
  };
}

export default function TsubasaFields() {
  const { tx } = useI18n();
  const streams = Form.useWatch(['tsubasa', 'streams']);
  const fec = Form.useWatch(['tsubasa', 'fec']);
  return (
    <>
      <div className="mcui-form-grid-2">
        <Form.Item
          name={['tsubasa', 'tunAddr']}
          label={tx('服务端 TUN 地址 (IPv4 CIDR)', 'Server TUN address (IPv4 CIDR)')}
          extra={tx('使用私有子网内的主机地址，前缀 /8 至 /30', 'Use a host in a private subnet, prefix /8 to /30')}
          rules={[{ required: true, whitespace: true, message: tx('请输入 TUN 地址', 'Enter a TUN address') }]}
        >
          <Input className="mono" placeholder="10.9.0.1/24" />
        </Form.Item>
        <Form.Item
          name={['tsubasa', 'portEnd']}
          label={tx('UDP 结束端口', 'UDP end port')}
          extra={tx('留空或 0 使用单端口，范围最多 64 个端口', 'Blank or 0 for one port; up to 64 ports per range')}
          dependencies={['port']}
          rules={[({ getFieldValue }) => ({
            async validator(_, end?: number) {
              const start = getFieldValue('port');
              if (end && (end < start || end - start >= 64)) {
                throw new Error(tx('结束端口必须在起始端口至起始端口 + 63 之间', 'End port must be between the start port and start port + 63'));
              }
            },
          })]}
        >
          <InputNumber min={0} max={65535} precision={0} style={{ width: '100%' }} />
        </Form.Item>
      </div>
      <div className="mcui-form-grid-3">
        <Form.Item name={['tsubasa', 'gateway']} label={tx('网关模式', 'Gateway')} valuePropName="checked">
          <Switch />
        </Form.Item>
        <Form.Item name={['tsubasa', 'streams']} label={tx('流模式 (Streams)', 'Streams')} valuePropName="checked">
          <Switch />
        </Form.Item>
        <Form.Item name={['tsubasa', 'maxRate']} label={tx('流速率上限', 'Max stream rate')}>
          <Input disabled={streams === false} placeholder={tx('如 100M，留空不限', 'e.g. 100M, blank for no limit')} />
        </Form.Item>
        <Form.Item name={['tsubasa', 'fec']} label={tx('前向纠错 (FEC)', 'Forward error correction (FEC)')} valuePropName="checked">
          <Switch />
        </Form.Item>
        <Form.Item name={['tsubasa', 'harq']} label={tx('混合重传 (HARQ)', 'Hybrid ARQ (HARQ)')} valuePropName="checked" tooltip={tx('仅在开启 FEC 时生效', 'Requires FEC')}>
          <Switch disabled={fec === false} />
        </Form.Item>
        <Form.Item name={['tsubasa', 'obfs']} label={tx('混淆 (Obfs)', 'Obfuscation')} valuePropName="checked">
          <Switch />
        </Form.Item>
      </div>
    </>
  );
}
