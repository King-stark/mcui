import { Form, Input, InputNumber, Switch } from 'antd';
import { useI18n } from './i18n';

export function tsubasaGeneration(tag = '') {
  const match = /^v([1-9][0-9]{2,})\.(?:0[1-9]|[1-9][0-9]+)$/.exec(tag);
  return match ? Number(match[1]) : 0;
}

// Keep all editable values on load. Filter by the selected node only when
// building a structured payload, including the form-to-JSON preview.
export function tsubasaSettings(values: Record<string, unknown> = {}, generation?: number) {
  const text = (value: unknown) => typeof value === 'string' ? value.trim() : '';
  return {
    tunAddr: typeof values.tunAddr === 'string' ? values.tunAddr.trim() : '10.9.0.1/24',
    portEnd: typeof values.portEnd === 'number' ? values.portEnd : 0,
    gateway: values.gateway !== false,
    streams: values.streams !== false,
    fec: values.fec !== false,
    harq: values.harq !== false,
    obfs: values.obfs !== false,
    maxRate: values.streams !== false ? text(values.maxRate) : '',
    ...(generation === undefined || text(values.reorderHold) ? { reorderHold: text(values.reorderHold) } : {}),
    ...((generation === undefined || generation >= 300) && {
      tunAddr6: text(values.tunAddr6),
      clientToClient: values.clientToClient === true,
    }),
    ...((generation === undefined || generation >= 310) && {
      reorderDepth: typeof values.reorderDepth === 'number' ? values.reorderDepth : 0,
      connWindow: values.streams !== false ? text(values.connWindow) : '',
      control: values.control === true,
    }),
  };
}

export default function TsubasaFields({ generation }: { generation: number }) {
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
        <Form.Item name={['tsubasa', 'reorderHold']} label={tx('乱序等待时间', 'Reorder hold')} tooltip={tx('等待丢失数据包的时长，留空使用默认值 40ms', 'How long to wait for missing packets. Default: 40ms.')}>
          <Input placeholder="40ms" />
        </Form.Item>
        {generation >= 310 && (
          <>
            <Form.Item name={['tsubasa', 'reorderDepth']} label={tx('乱序缓冲深度', 'Reorder depth')} tooltip={tx('最多暂存的包数，0 使用默认值 256', 'Packets to hold. 0 uses the default of 256.')}>
              <InputNumber min={0} max={65536} precision={0} style={{ width: '100%' }} />
            </Form.Item>
            <Form.Item name={['tsubasa', 'connWindow']} label={tx('每客户端流窗口', 'Stream window per client')} tooltip={tx('仅流模式生效。整数加 K、M 或 G，范围 256K 至 1024G', 'Streams only. Integer with K, M or G, from 256K to 1024G.')}>
              <Input disabled={streams === false} placeholder="32M" />
            </Form.Item>
          </>
        )}
      </div>
      {generation >= 300 && (
        <div className="mcui-form-grid-3">
          <Form.Item name={['tsubasa', 'tunAddr6']} label={tx('隧道 IPv6 地址', 'Tunnel IPv6 address')} tooltip={tx('可选，填写 /64 至 /120 的 ULA 主机地址。启用后需重新下载客户端 TOML。', 'Optional ULA host with /64 to /120 prefix. Download the client TOML again after enabling.')}>
            <Input className="mono" placeholder="fd09::1/64" />
          </Form.Item>
          <Form.Item name={['tsubasa', 'clientToClient']} label={tx('允许客户端互访', 'Allow peer traffic')} valuePropName="checked" tooltip={tx('允许同一入站的客户端通过隧道互访，默认隔离', 'Allow clients on this inbound to reach each other. Isolated by default.')}>
            <Switch />
          </Form.Item>
          {generation >= 310 && (
            <Form.Item name={['tsubasa', 'control']} label={tx('本地控制接口', 'Local control API')} valuePropName="checked" tooltip={tx('仅在节点内核目录创建 control.sock，不开放 TCP 端口', 'Creates control.sock in the node core directory. No TCP port is exposed.')}>
              <Switch />
            </Form.Item>
          )}
        </div>
      )}
    </>
  );
}
