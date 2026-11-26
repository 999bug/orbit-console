import { KeyOutlined, ReloadOutlined, ThunderboltOutlined } from '@ant-design/icons';
import { Alert, App, Button, Form, Input, InputNumber, Modal, Select, Space, Typography } from 'antd';
import { useCallback, useEffect, useState } from 'react';
import { api } from '@/lib/api';
import type { QuickAddHostInput, QuickAddHostResult, SSHCredential } from '@/types';

export interface QuickAddInstallDraft {
  host: QuickAddHostResult['host'];
  credentialId: number;
  address: string;
  port: number;
  testResult: QuickAddHostResult['ssh_test'];
}

interface QuickAddHostModalProps {
  open: boolean;
  onClose: () => void;
  onManageCredentials: () => void;
  onQuickAdded: (result: QuickAddHostResult, draft: QuickAddInstallDraft) => void;
}

function QuickAddForm({ open, onClose, onManageCredentials, onQuickAdded }: Omit<QuickAddHostModalProps, 'open'> & { open: boolean }) {
  const [form] = Form.useForm<QuickAddHostInput>();
  const [credentials, setCredentials] = useState<SSHCredential[]>([]);
  const [loading, setLoading] = useState(false);
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState<string>();
  const { message } = App.useApp();

  const loadCredentials = useCallback(() => {
    const controller = new AbortController();
    setLoading(true);
    setError(undefined);
    api.sshCredentials(controller.signal)
      .then((items) => {
        setCredentials(items);
        const selected = form.getFieldValue('credential_id');
        if (!selected && items[0]) {
          form.setFieldsValue({ credential_id: items[0].id, port: items[0].port });
        }
      })
      .catch((reason: unknown) => {
        if (!(reason instanceof DOMException && reason.name === 'AbortError')) setError(reason instanceof Error ? reason.message : 'SSH 凭据加载失败');
      })
      .finally(() => {
        if (!controller.signal.aborted) setLoading(false);
      });
    return () => controller.abort();
  }, [form]);

  useEffect(() => {
    if (open) return loadCredentials();
  }, [open, loadCredentials]);

  const submit = async (values: QuickAddHostInput) => {
    setSubmitting(true);
    setError(undefined);
    const input: QuickAddHostInput = {
      name: values.name.trim(),
      description: values.description?.trim() ?? '',
      allowed_roots: values.allowed_roots.map((root) => root.trim()).filter(Boolean),
      credential_id: Number(values.credential_id),
      address: values.address.trim(),
      port: Number(values.port) || 22,
    };
    try {
      const result = await api.quickAddHost(input);
      message.success('SSH 验证通过，主机已创建；请核对指纹并安装 Agent。');
      onQuickAdded(result, {
        host: result.host,
        credentialId: input.credential_id,
        address: input.address,
        port: input.port,
        testResult: result.ssh_test,
      });
      onClose();
    } catch (reason) {
      const text = reason instanceof Error ? reason.message : '一键添加失败';
      setError(text);
      message.error(text);
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <Form form={form} layout="vertical" initialValues={{ port: 22, allowed_roots: ['/srv/data'] }} onFinish={submit} requiredMark="optional">
      <Alert
        type="info"
        showIcon
        message="验证 SSH 后立即创建主机"
        description="控制服务会使用所选凭据连接目标主机并读取系统信息；下一步仍需核对主机指纹，确认后才会安装 Agent。"
      />
      {error && <Alert className="section-gap" type="error" showIcon message="一键添加未完成" description={error} />}
      <div className="form-section-title section-gap">连接信息</div>
      <Form.Item name="credential_id" label="SSH 凭据" rules={[{ required: true, message: '请选择预先创建的 SSH 凭据' }]}>
        <Select
          className="full-width"
          loading={loading}
          placeholder={loading ? '正在加载凭据…' : '选择用户名和密码'}
          notFoundContent={!loading && !error ? <div className="inline-empty"><KeyOutlined /><span>还没有可用凭据</span><Button type="link" onClick={onManageCredentials}>先创建 SSH 凭据</Button></div> : undefined}
          options={credentials.map((credential) => ({ value: credential.id, label: `${credential.name} · ${credential.username}@:${credential.port}` }))}
          onChange={(value: number) => {
            const credential = credentials.find((item) => item.id === value);
            if (credential) form.setFieldsValue({ port: credential.port });
          }}
        />
      </Form.Item>
      <div className="form-grid two-columns">
        <Form.Item name="address" label="SSH 地址" rules={[{ required: true, whitespace: true, message: '请输入 IP 或域名' }]}>
          <Input placeholder="192.168.1.10" maxLength={255} />
        </Form.Item>
        <Form.Item name="port" label="SSH 端口" rules={[{ required: true }]}>
          <InputNumber min={1} max={65535} className="full-width" />
        </Form.Item>
      </div>
      <div className="form-section-title">主机信息与保护目录</div>
      <Form.Item name="name" label="主机名称" extra="留空时使用 SSH 返回的主机名">
        <Input placeholder="可选，例如：backup-source-01" maxLength={100} />
      </Form.Item>
      <Form.Item name="description" label="描述">
        <Input.TextArea rows={2} placeholder="记录用途、环境或负责人" maxLength={500} />
      </Form.Item>
      <Form.Item name="allowed_roots" label="允许访问的根目录" rules={[{ required: true, message: '请至少配置一个保护目录' }]} extra="Agent 只能在这些绝对路径内执行文件操作；输入后按回车添加。">
        <Select mode="tags" tokenSeparators={[',']} placeholder="/data/backup-test" options={['/srv/data', '/data', '/opt'].map((value) => ({ value }))} />
      </Form.Item>
      <div className="modal-actions">
        <Space>
          <Button onClick={onClose}>取消</Button>
          <Button icon={<ReloadOutlined />} loading={loading} onClick={() => loadCredentials()}>刷新凭据</Button>
        </Space>
        <Button type="primary" icon={<ThunderboltOutlined />} htmlType="submit" loading={submitting} disabled={!credentials.length}>验证并添加主机</Button>
      </div>
      <Typography.Paragraph type="secondary" className="form-tip">没有凭据？关闭此窗口后在主机管理页打开“SSH 凭据”，或直接在此创建。</Typography.Paragraph>
    </Form>
  );
}

export function QuickAddHostModal(props: QuickAddHostModalProps) {
  return (
    <Modal title="一键添加 Linux 主机" open={props.open} onCancel={props.onClose} footer={null} width={640} destroyOnHidden>
      {props.open && <QuickAddForm {...props} />}
    </Modal>
  );
}
