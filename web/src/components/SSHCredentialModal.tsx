import { DeleteOutlined, KeyOutlined, PlusOutlined, ReloadOutlined, SafetyCertificateOutlined } from '@ant-design/icons';
import { Alert, App, Button, Card, Form, Input, InputNumber, Modal, Space, Table, Typography } from 'antd';
import type { ColumnsType } from 'antd/es/table';
import { useCallback, useEffect, useState } from 'react';
import { api } from '@/lib/api';
import { formatDateTime } from '@/lib/format';
import type { SSHCredential, SSHCredentialInput } from '@/types';

interface SSHCredentialModalProps {
  open: boolean;
  onClose: () => void;
  onChanged?: () => void;
}

function CredentialForm({ onSaved }: { onSaved: (credential: SSHCredential) => void }) {
  const [form] = Form.useForm<SSHCredentialInput>();
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string>();
  const { message } = App.useApp();

  const submit = async (values: SSHCredentialInput) => {
    setSaving(true);
    setError(undefined);
    try {
      const credential = await api.createSSHCredential({
        name: values.name.trim(),
        username: values.username.trim(),
        password: values.password,
        sudo_password: values.sudo_password ?? '',
        port: Number(values.port) || 22,
      });
      form.resetFields();
      form.setFieldsValue({ port: 22 });
      message.success('SSH 凭据已加密保存');
      onSaved(credential);
    } catch (reason) {
      const text = reason instanceof Error ? reason.message : '凭据创建失败';
      setError(text);
      message.error(text);
    } finally {
      setSaving(false);
    }
  };

  return (
    <Card size="small" title="新建 SSH 凭据" className="section-gap">
      {error && <Alert className="section-gap-small" type="error" showIcon message={error} />}
      <Form form={form} layout="vertical" initialValues={{ port: 22, password: '', sudo_password: '' }} onFinish={submit}>
        <div className="form-grid two-columns">
          <Form.Item name="name" label="凭据名称" rules={[{ required: true, whitespace: true, message: '请输入便于识别的名称' }]}>
            <Input placeholder="例如：备份测试机-root" maxLength={100} />
          </Form.Item>
          <Form.Item name="username" label="SSH 用户名" rules={[{ required: true, whitespace: true, message: '请输入 SSH 用户名' }]}>
            <Input placeholder="root" maxLength={200} autoComplete="off" />
          </Form.Item>
          <Form.Item name="password" label="SSH 密码" rules={[{ required: true, message: '请输入 SSH 密码' }]}>
            <Input.Password placeholder="加密保存，之后不可查看" autoComplete="new-password" maxLength={4096} />
          </Form.Item>
          <Form.Item name="sudo_password" label="sudo 密码" extra="免密 sudo 可留空">
            <Input.Password placeholder="可选" autoComplete="new-password" maxLength={4096} />
          </Form.Item>
          <Form.Item name="port" label="默认 SSH 端口" rules={[{ required: true }]}>
            <InputNumber min={1} max={65535} className="full-width" />
          </Form.Item>
        </div>
        <Button type="primary" htmlType="submit" icon={<PlusOutlined />} loading={saving}>加密保存凭据</Button>
      </Form>
    </Card>
  );
}

export function SSHCredentialModal({ open, onClose, onChanged }: SSHCredentialModalProps) {
  const [credentials, setCredentials] = useState<SSHCredential[]>([]);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<string>();
  const { message, modal } = App.useApp();

  const load = useCallback(() => {
    const controller = new AbortController();
    setLoading(true);
    setError(undefined);
    api.sshCredentials(controller.signal)
      .then(setCredentials)
      .catch((reason: unknown) => {
        if (!(reason instanceof DOMException && reason.name === 'AbortError')) setError(reason instanceof Error ? reason.message : '凭据加载失败');
      })
      .finally(() => {
        if (!controller.signal.aborted) setLoading(false);
      });
    return () => controller.abort();
  }, []);

  useEffect(() => {
    if (!open) return;
    return load();
  }, [open, load]);

  const remove = (credential: SSHCredential) => {
    modal.confirm({
      title: `删除凭据「${credential.name}」？`,
      content: '删除后无法再通过该凭据测试 SSH 或安装 Agent；已安装的 Agent 不受影响。',
      okText: '删除凭据',
      okButtonProps: { danger: true },
      onOk: async () => {
        try {
          await api.deleteSSHCredential(credential.id);
          message.success('凭据已删除');
          load();
          onChanged?.();
        } catch (reason) {
          message.error(reason instanceof Error ? reason.message : '凭据删除失败');
          throw reason;
        }
      },
    });
  };

  const columns: ColumnsType<SSHCredential> = [
    { title: '名称', dataIndex: 'name', render: (value: string) => <span className="host-name"><KeyOutlined />{value}</span> },
    { title: '用户名', dataIndex: 'username', render: (value: string) => <span className="mono">{value}</span> },
    { title: '端口', dataIndex: 'port', width: 90, render: (value: number) => <span className="mono">{value}</span> },
    { title: '创建时间', dataIndex: 'created_at', width: 180, render: (value: string) => <span className="mono">{formatDateTime(value)}</span> },
    { title: '操作', key: 'actions', width: 90, render: (_, credential) => <Button type="link" danger size="small" icon={<DeleteOutlined />} onClick={() => remove(credential)}>删除</Button> },
  ];

  return (
    <Modal title="SSH 凭据管理" open={open} onCancel={onClose} footer={<Button onClick={onClose}>关闭</Button>} width={860} destroyOnHidden>
      <Alert
        type="info"
        showIcon
        icon={<SafetyCertificateOutlined />}
        message="凭据仅用于控制服务连接目标主机"
        description="密码和 sudo 密码使用 AES-GCM 加密保存，列表和接口不会返回明文；添加主机时只需选择凭据名称。"
      />
      <div className="list-toolbar section-gap">
        <Typography.Text strong>已保存凭据</Typography.Text>
        <Button icon={<ReloadOutlined />} loading={loading} onClick={load}>刷新</Button>
      </div>
      {error ? (
        <Alert type="error" showIcon message="凭据加载失败" description={error} action={<Button onClick={load}>重试</Button>} />
      ) : (
        <Table<SSHCredential>
          rowKey="id"
          columns={columns}
          dataSource={credentials}
          loading={loading}
          size="small"
          scroll={{ x: 720 }}
          pagination={{ pageSize: 8, hideOnSinglePage: true }}
          locale={{ emptyText: <Space direction="vertical"><KeyOutlined /><span>还没有 SSH 凭据</span></Space> }}
        />
      )}
      <CredentialForm onSaved={() => { load(); onChanged?.(); }} />
    </Modal>
  );
}
