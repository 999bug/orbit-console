import { Alert, App, Button, Form, Input, Modal, Switch } from 'antd';
import { useState } from 'react';
import type { Cluster, ClusterInput } from '@/types';

interface ClusterFormModalProps {
  open: boolean;
  cluster?: Cluster;
  onClose: () => void;
  onSubmit: (input: ClusterInput) => Promise<void>;
}

interface ClusterFormValues {
  name: string;
  masters: string;
  enabled: boolean;
}

function ClusterForm({ cluster, onClose, onSubmit }: Omit<ClusterFormModalProps, 'open'>) {
  const [form] = Form.useForm<ClusterFormValues>();
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string>();
  const { message } = App.useApp();

  const submit = async (values: ClusterFormValues) => {
    setSaving(true);
    setError(undefined);
    try {
      if (cluster && cluster.type !== 'kudu') throw new Error('该表单只能编辑 Kudu 集群');
      await onSubmit({
        name: values.name.trim(),
        type: 'kudu' as const,
        config: { ...cluster?.config, masters: values.masters.trim() },
        enabled: values.enabled,
      });
    } catch (reason) {
      const text = reason instanceof Error ? reason.message : '集群配置保存失败';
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
        id="kudu-cluster-form"
        form={form}
        layout="vertical"
        initialValues={{
          name: cluster?.name ?? '',
          masters: cluster?.config.masters ?? '',
          enabled: cluster?.enabled ?? true,
        }}
        onFinish={submit}
        requiredMark="optional"
      >
        <Form.Item name="name" label="集群名称" rules={[{ required: true, whitespace: true, message: '请输入集群名称' }]}>
          <Input placeholder="例如：测试 Kudu 集群" maxLength={100} autoFocus />
        </Form.Item>
        <Form.Item
          name="masters"
          label="Master RPC 地址"
          rules={[
            { required: true, whitespace: true, message: '请输入 master 地址' },
            {
              pattern: /^[^\s,]+:\d+(?:\s*,\s*[^\s,]+:\d+)*$/,
              message: '格式应为 host:port，多个地址使用英文逗号分隔',
            },
          ]}
          extra="使用 Kudu master RPC 端口，不是 Master Web UI 端口。保存后可在列表中测试连接。"
        >
          <Input.TextArea
            className="code-editor"
            rows={3}
            placeholder="192.168.46.23:7051,192.168.46.23:7151,192.168.46.23:7251"
            spellCheck={false}
          />
        </Form.Item>
        <Form.Item name="enabled" label="启用集群" valuePropName="checked" extra="停用后不会出现在 Kudu 工作台的集群选择器中。">
          <Switch />
        </Form.Item>
        <Alert
          className="section-gap-small"
          type="info"
          showIcon
          message="连接配置由控制平面保存，并通过 Java Worker 访问 Kudu；浏览器不会直接连接集群。"
        />
        <div className="modal-actions">
          <Button onClick={onClose} disabled={saving}>取消</Button>
          <Button type="primary" htmlType="submit" loading={saving}>{cluster ? '保存修改' : '添加集群'}</Button>
        </div>
      </Form>
    </>
  );
}

export function ClusterFormModal({ open, cluster, onClose, onSubmit }: ClusterFormModalProps) {
  return (
    <Modal
      title={cluster ? '编辑 Kudu 集群' : '添加 Kudu 集群'}
      open={open}
      onCancel={onClose}
      footer={null}
      width={560}
      destroyOnHidden
    >
      {open && <ClusterForm key={cluster?.id ?? 'new'} cluster={cluster} onClose={onClose} onSubmit={onSubmit} />}
    </Modal>
  );
}
