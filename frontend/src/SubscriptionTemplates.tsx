import { useEffect, useState } from 'react';
import {
  Alert, Button, Col, Flex, Form, Input, InputNumber, Modal, Popconfirm, Row, Select,
  Space, Spin, Table, Tag, Typography, message,
} from 'antd';
import { PlusOutlined, UndoOutlined } from '@ant-design/icons';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { apiRequest } from './api';
import { useI18n, type TxFn } from './i18n';

const endpoint = '/api/subscriptions/templates';
const queryKey = ['subscription-templates'];
const formats = { clash: 'Clash / Mihomo', singbox: 'sing-box' };
type Format = keyof typeof formats;
interface Template {
  id: number;
  name: string;
  format: Format;
  groupName: string;
  mixedPort: number;
  testUrl: string;
  intervalSeconds: number;
}
type Draft = Omit<Template, 'id'>;

function defaults(format: Format) {
  const clash = format === 'clash';
  return {
    format, groupName: clash ? 'Proxy' : 'proxy', mixedPort: clash ? 7890 : 2080,
    testUrl: 'https://www.gstatic.com/generate_204', intervalSeconds: clash ? 300 : 180,
  };
}

function explain(error: Error, tx: TxFn) {
  const reason = error.message;
  if (reason.startsWith('template is assigned')) return tx('请先解除订阅方案对该模板的引用，再删除或更改格式。', reason);
  if (reason.startsWith('template name')) return tx('模板名称已存在。', reason);
  if (reason.startsWith('name must')) return tx('名称须为 1–64 个字符，可使用文字、数字、空格及 _().-。', reason);
  if (reason.startsWith('groupName')) return tx('分组名不能使用保留名称；以字母、汉字或数字开头，可含空格及 _.-。', reason);
  if (reason.startsWith('testUrl')) return tx('请输入 HTTPS 域名和简单路径，不含端口、参数或凭据。', reason);
  if (reason.startsWith('intervalSeconds')) return tx('测速间隔应为 30–1800 秒。', reason);
  if (reason.startsWith('mixedPort')) return tx('混合端口应为 1–65535。', reason);
  return reason;
}

function TemplateEditor({ initial, onClose }: { initial: Template; onClose: () => void }) {
  const { tx } = useI18n();
  const client = useQueryClient();
  const [form] = Form.useForm<Draft>();
  const { id, ...fields } = initial;
  const draft = Form.useWatch([], form) ?? fields;
  const body = JSON.stringify(draft);
  const [debounced, setDebounced] = useState(body);
  useEffect(() => {
    const timer = window.setTimeout(() => setDebounced(body), 350);
    return () => window.clearTimeout(timer);
  }, [body]);
  const preview = useQuery({
    queryKey: ['subscription-template-preview', debounced],
    queryFn: ({ signal }) => apiRequest<{ content: string }>(`${endpoint}/preview`, { method: 'POST', body: debounced, signal }),
    gcTime: 0, retry: false, refetchOnWindowFocus: false,
  });
  const pending = debounced !== body || preview.isPending;
  const save = useMutation({
    mutationFn: (values: Draft) => apiRequest<Template>(id ? `${endpoint}/${id}` : endpoint, {
      method: id ? 'PUT' : 'POST', body: JSON.stringify(values),
    }),
    onSuccess: () => {
      void client.invalidateQueries({ queryKey });
      message.success(tx('模板已保存', 'Template saved'));
      onClose();
    },
    onError: error => message.error(explain(error, tx)),
  });
  const required = { required: true, message: tx('此项必填', 'Required') };
  return (
    <Modal open width={940} title={id ? tx('编辑订阅模板', 'Edit template') : tx('新建订阅模板', 'New template')}
      onCancel={onClose} cancelText={tx('取消', 'Cancel')} okText={tx('保存', 'Save')}
      onOk={() => form.submit()} okButtonProps={{ disabled: pending || !preview.isSuccess }} confirmLoading={save.isPending}>
      <Row gutter={[16, 16]} style={{ marginInline: 0 }}>
        <Col xs={24} md={12}>
          <Form form={form} layout="vertical" initialValues={fields} disabled={save.isPending}
            onFinish={values => { if (!pending && preview.isSuccess) save.mutate(values); }}>
            <Form.Item name="name" label={tx('模板名称', 'Template name')} rules={[required, {
              pattern: /^[\p{L}\p{N} _().-]{1,64}$/u, whitespace: true,
              message: tx('可使用文字、数字、空格及 _().-', 'Use letters, numbers, spaces or _().-'),
            }]}>
              <Input maxLength={64} placeholder={tx('例如：家庭网络', 'e.g. Home network')} />
            </Form.Item>
            <Form.Item name="format" label={tx('格式（切换将恢复默认参数）', 'Format (switching resets settings)')}>
              <Select options={Object.entries(formats).map(([value, label]) => ({ value, label }))}
                onChange={(format: Format) => form.setFieldsValue(defaults(format))} />
            </Form.Item>
            <Form.Item name="groupName" label={tx('选择分组名', 'Selector group')} rules={[required]}>
              <Input maxLength={64} />
            </Form.Item>
            <Row gutter={12}>
              <Col span={12}>
                <Form.Item name="mixedPort" label={tx('本地混合端口', 'Local mixed port')} rules={[required]}>
                  <InputNumber style={{ width: '100%' }} min={1} max={65535} precision={0} />
                </Form.Item>
              </Col>
              <Col span={12}>
                <Form.Item name="intervalSeconds" label={tx('测速间隔（秒）', 'Test interval (s)')} rules={[required]}>
                  <InputNumber style={{ width: '100%' }} min={30} max={1800} precision={0} />
                </Form.Item>
              </Col>
            </Row>
            <Form.Item name="testUrl" label={tx('自动测速地址', 'Auto-test URL')} rules={[required]}
              extra={tx('由订阅客户端访问。请使用可信的 HTTPS 域名和简单路径。', 'Clients contact this URL. Use a trusted HTTPS domain and simple path.')}>
              <Input maxLength={512} />
            </Form.Item>
            <Button icon={<UndoOutlined />} onClick={() => form.setFieldsValue(defaults(form.getFieldValue('format')))}>
              {tx('恢复默认参数', 'Restore defaults')}
            </Button>
          </Form>
        </Col>
        <Col xs={24} md={12}>
          <Flex vertical gap={8}>
            <Typography.Text strong>{tx('实时预览 · 示例节点', 'Live preview · Sample nodes')}</Typography.Text>
            <Typography.Text type="secondary">{tx('使用虚构凭据生成，不执行网络测试。', 'Uses dummy credentials. No connectivity test is run.')}</Typography.Text>
            {pending ? <Spin /> : preview.isError ? (
              <Alert type="warning" showIcon title={explain(preview.error, tx)} />
            ) : (
              <pre className="code-box mono" style={{ margin: 0, maxHeight: 'min(52vh, 500px)', overflow: 'auto', whiteSpace: 'pre' }}>
                {preview.data?.content}
              </pre>
            )}
          </Flex>
        </Col>
      </Row>
    </Modal>
  );
}

export default function SubscriptionTemplates() {
  const { tx } = useI18n();
  const client = useQueryClient();
  const [editor, setEditor] = useState<Template>();
  const templates = useQuery({ queryKey, queryFn: ({ signal }) => apiRequest<Template[]>(endpoint, { signal }) });
  const remove = useMutation({
    mutationFn: (id: number) => apiRequest(`${endpoint}/${id}`, { method: 'DELETE' }),
    onSuccess: () => {
      void client.invalidateQueries({ queryKey });
      message.success(tx('模板已删除', 'Template deleted'));
    },
    onError: error => message.error(explain(error, tx)),
  });
  return (
    <Flex vertical gap={16}>
      <Flex wrap gap={12} justify="space-between" align="center">
        <Typography.Text type="secondary">
          {tx('在订阅方案中选择模板。仅匹配的格式会使用自定义参数，其余格式保留内置默认值。',
            'Choose a template in a subscription profile. Only the matching format changes; other formats keep their built-in defaults.')}
        </Typography.Text>
        <Button type="primary" icon={<PlusOutlined />} onClick={() => setEditor({ id: 0, name: '', ...defaults('clash') })}>
          {tx('新建模板', 'New template')}
        </Button>
      </Flex>
      {templates.isError ? (
        <Alert type="error" showIcon title={tx('无法加载模板', 'Could not load templates')}
          action={<Button onClick={() => templates.refetch()}>{tx('重试', 'Retry')}</Button>} />
      ) : (
        <Table<Template> rowKey="id" loading={templates.isPending} dataSource={templates.data} scroll={{ x: 560 }}
          pagination={{ hideOnSinglePage: true }} columns={[
            { title: tx('模板名称', 'Name'), dataIndex: 'name', ellipsis: true },
            { title: tx('格式', 'Format'), width: 152, render: (_, item) => <Tag>{formats[item.format]}</Tag> },
            { title: tx('分组', 'Group'), dataIndex: 'groupName', ellipsis: true },
            { title: tx('混合端口', 'Port'), dataIndex: 'mixedPort', width: 100, responsive: ['md'] },
            { title: tx('操作', 'Actions'), width: 158, render: (_, item) => (
              <Space>
                <Button size="small" onClick={() => setEditor(item)}>{tx('编辑', 'Edit')}</Button>
                <Popconfirm title={tx('确定删除该模板？', 'Delete this template?')} onConfirm={() => remove.mutate(item.id)}>
                  <Button size="small" danger loading={remove.isPending && remove.variables === item.id}>{tx('删除', 'Delete')}</Button>
                </Popconfirm>
              </Space>
            ) },
          ]} />
      )}
      {editor && <TemplateEditor initial={editor} onClose={() => setEditor(undefined)} />}
    </Flex>
  );
}
