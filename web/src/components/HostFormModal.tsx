import { Alert, App, Button, Form, Input, Modal, Select } from 'antd';
import { useState } from 'react';
import type { Host, HostInput } from '@/types';

interface HostFormModalProps {
  open: boolean;
  host?: Host;
  onClose: () => void;
  onSubmit: (input: HostInput) => Promise<void>;
}

function HostForm({ host, onClose, onSubmit }: Omit<HostFormModalProps, 'open'>) {
  const [form] = Form.useForm<HostInput>();
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string>();
  const { message } = App.useApp();

  const submit = async (values: HostInput) => {
    setSaving(true);
    setError(undefined);
    try {
      await onSubmit({
        ...values,
        name: values.name.trim(),
        description: values.description?.trim() ?? '',
        allowed_roots: values.allowed_roots.map((root) => root.trim()).filter(Boolean),
      });
    } catch (reason) {
      const text = reason instanceof Error ? reason.message : (host ? '主机保存失败' : '主机创建失败');
      setError(text);
      message.error(text);
    } finally {
      setSaving(false);
    }
  };

  return (
    <>
    {error && <Alert className="section-gap-small" type="error" showIcon message={error} />}
    <Form
      form={form}
      layout="vertical"
      initialValues={{
        name: host?.name ?? '',
        description: host?.description ?? '',
        allowed_roots: host?.allowed_roots.length ? host.allowed_roots : ['/srv/data'],
      }}
      onFinish={submit}
      requiredMark="optional"
    >
      <Form.Item name="name" label="主机名称" rules={[{ required: true, message: '请输入主机名称' }]}>
        <Input placeholder="例如：生产环境文件服务器" maxLength={100} autoFocus />
      </Form.Item>
      <Form.Item name="description" label="描述">
        <Input.TextArea rows={3} placeholder="记录主机用途、环境或负责人" maxLength={500} />
      </Form.Item>
      <Form.Item
        name="allowed_roots"
        label="允许访问的根目录"
        rules={[{ required: true, message: '请至少配置一个根目录' }]}
        extra="Agent 只能访问这些绝对路径内的文件；Linux 填 /srv/data，Windows（Win10+）填 D:\data。输入后按回车添加。"
      >
        <Select
          mode="tags"
          tokenSeparators={[',']}
          placeholder="/srv/data 或 D:\data"
          options={['/srv/data', '/srv', '/opt', '/var/lib', '/data', 'D:\\data', 'E:\\backup'].map((value) => ({ value }))}
        />
      </Form.Item>
      <Alert
        className="section-gap-small"
        type={host ? 'warning' : 'info'}
        showIcon
        message={host
          ? '移除目录后，相关目录下的文件操作会立即被拒绝；请同步调整引用旧目录的定时任务。'
          : '创建后会生成一次性 enrollment_token，并提供手动安装和 SSH 安装入口。'}
      />
      <div className="modal-actions">
        <Button onClick={onClose}>取消</Button>
        <Button type="primary" htmlType="submit" loading={saving}>{host ? '保存修改' : '创建并配置'}</Button>
      </div>
    </Form>
    </>
  );
}

export function HostFormModal({ open, host, onClose, onSubmit }: HostFormModalProps) {
  return (
    <Modal title={host ? '编辑主机与保护目录' : '添加主机'} open={open} onCancel={onClose} footer={null} width={560} destroyOnHidden>
      {open && <HostForm host={host} onClose={onClose} onSubmit={onSubmit} />}
    </Modal>
  );
}
