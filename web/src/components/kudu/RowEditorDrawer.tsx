import { Alert, Button, Checkbox, Drawer, Form, Input, Select, Space, Tag, Typography } from 'antd';
import type { FormInstance } from 'antd';
import { useState } from 'react';
import type { ChangeEvent } from 'react';
import { localInputToMicros, microsToLocalInput } from '@/lib/format';
import type { KuduColumnDef, KuduMutationOp, KuduRow } from '@/types';

interface RowEditorFormValue {
  op: KuduMutationOp;
  values: Record<string, string | undefined>;
  nulls: Record<string, boolean>;
}

export interface RowMutationPayload {
  op: KuduMutationOp;
  rows: KuduRow[];
}

interface RowEditorDrawerProps {
  open: boolean;
  table: string;
  columns: KuduColumnDef[];
  primaryKey: string[];
  mode: 'create' | 'edit';
  row?: KuduRow;
  onClose: () => void;
  onSave: (payload: RowMutationPayload) => Promise<void>;
}

function inputValue(value: unknown, column: KuduColumnDef): string {
  if (value === null || value === undefined) return '';
  if (column.type === 'UNIXTIME_MICROS') return microsToLocalInput(value);
  return String(value);
}

function MicrosInput({
  value,
  onChange,
  disabled,
}: {
  value?: string;
  onChange?: (value: string) => void;
  disabled: boolean;
}) {
  const [mode, setMode] = useState<'datetime' | 'micros'>('datetime');
  const dateValue = value && !/^-?\d+$/.test(value) ? value : microsToLocalInput(value);
  const microsValue = value?.includes('T') ? localInputToMicros(value) ?? '' : value ?? '';
  return (
    <Space.Compact block>
      <Select
        aria-label="UNIXTIME_MICROS 输入方式"
        value={mode}
        disabled={disabled}
        onChange={setMode}
        options={[{ value: 'datetime', label: '日期时间' }, { value: 'micros', label: '微秒' }]}
        style={{ width: 96 }}
      />
      {mode === 'datetime' ? (
        <Input
          type="datetime-local"
          step={0.000001}
          value={dateValue}
          disabled={disabled}
          placeholder="精确到微秒"
          onChange={(event) => onChange?.(event.target.value)}
        />
      ) : (
        <Input
          className="mono"
          value={microsValue}
          disabled={disabled}
          placeholder="UNIXTIME_MICROS 整数"
          onChange={(event) => onChange?.(event.target.value)}
        />
      )}
    </Space.Compact>
  );
}

function ValueInput({
  form,
  column,
  disabled,
  value,
  onChange,
}: {
  form: FormInstance<RowEditorFormValue>;
  column: KuduColumnDef;
  disabled: boolean;
  value?: string;
  onChange?: (value: string | ChangeEvent<HTMLInputElement | HTMLTextAreaElement>) => void;
}) {
  const isNull = Form.useWatch(['nulls', column.name], form) ?? false;
  const common = {
    value,
    onChange,
    disabled: disabled || isNull,
    placeholder: column.type === 'BINARY' ? 'Base64 编码的二进制值' : '未设置',
  };
  if (column.type === 'BOOL') {
    return (
      <Select
        allowClear
        value={value}
        onChange={onChange}
        disabled={common.disabled}
        placeholder="未设置"
        options={[{ value: 'true', label: 'true' }, { value: 'false', label: 'false' }]}
      />
    );
  }
  if (column.type === 'DATE') return <Input type="date" {...common} />;
  if (column.type === 'UNIXTIME_MICROS') return <MicrosInput value={value} onChange={onChange} disabled={common.disabled} />;
  if (column.type === 'BINARY') return <Input.TextArea rows={2} {...common} />;
  return <Input className={['STRING', 'VARCHAR'].includes(column.type) ? 'mono' : undefined} {...common} />;
}

function RowEditorForm({
  table,
  columns,
  primaryKey,
  mode,
  row,
  onSave,
  saving,
  onSavingChange,
}: Omit<RowEditorDrawerProps, 'open' | 'onClose'> & {
  saving: boolean;
  onSavingChange: (saving: boolean) => void;
}) {
  const [form] = Form.useForm<RowEditorFormValue>();
  const [error, setError] = useState<string>();

  const submit = async (values: RowEditorFormValue) => {
    setError(undefined);
    const mutation: KuduRow = {};
    try {
      for (const column of columns) {
        const isPrimaryKey = primaryKey.includes(column.name);
        if (values.nulls[column.name]) {
          if (!column.nullable) throw new Error(`非空列 ${column.name} 不能设为 NULL`);
          mutation[column.name] = null;
          continue;
        }
        if (mode === 'edit' && isPrimaryKey) {
          mutation[column.name] = row?.[column.name] ?? null;
          continue;
        }
        const raw = values.values[column.name] ?? '';
        if (!raw) {
          if (mode === 'create' && (isPrimaryKey || !column.nullable)) {
            throw new Error(`${isPrimaryKey ? '主键' : '非空'}列 ${column.name} 不能为空`);
          }
          continue;
        }
        if (mode === 'edit' && inputValue(row?.[column.name], column) === raw) continue;
        if (column.type === 'UNIXTIME_MICROS') {
          const micros = localInputToMicros(raw);
          if (micros === null) throw new Error(`列 ${column.name} 的时间格式不正确`);
          mutation[column.name] = micros;
        } else {
          mutation[column.name] = raw;
        }
      }
      for (const name of primaryKey) {
        if (!(name in mutation) || mutation[name] === null || mutation[name] === undefined) {
          throw new Error(`缺少主键列 ${name}`);
        }
      }
      if (!Object.keys(mutation).length) throw new Error('没有需要提交的字段');

      onSavingChange(true);
      await onSave({ op: mode === 'edit' ? 'UPDATE' : values.op, rows: [mutation] });
    } catch (reason) {
      setError(reason instanceof Error ? reason.message : '行数据提交失败');
    } finally {
      onSavingChange(false);
    }
  };

  return (
    <>
      {error && <Alert className="section-gap-small" type="error" showIcon message={error} />}
      <Form
        id="kudu-row-form"
        form={form}
        layout="vertical"
        aria-busy={saving}
        initialValues={{
          op: 'UPSERT',
          values: Object.fromEntries(columns.map((column) => [column.name, mode === 'edit' ? inputValue(row?.[column.name], column) : ''])),
          nulls: Object.fromEntries(columns.map((column) => [column.name, mode === 'edit' && (row?.[column.name] === null || row?.[column.name] === undefined)])),
        }}
        onFinish={submit}
        requiredMark="optional"
      >
        <Space direction="vertical" size="small" className="full-width">
          <Typography.Text type="secondary" className="mono path-text">{table}</Typography.Text>
          {mode === 'create' && (
            <Form.Item name="op" label="写入方式" rules={[{ required: true }]}>
              <Select
                options={[
                  { value: 'UPSERT', label: 'UPSERT · 存在则覆盖整行' },
                  { value: 'INSERT', label: 'INSERT · 主键冲突则失败' },
                ]}
              />
            </Form.Item>
          )}
          {columns.map((column) => {
            const isPrimaryKey = primaryKey.includes(column.name);
            const disabled = mode === 'edit' && isPrimaryKey;
            return (
              <div key={column.name} className="kudu-row-field">
                <Form.Item
                  name={['values', column.name]}
                  label={(
                    <Space size={6} wrap>
                      <span className="mono">{column.name}</span>
                      <Tag>{column.type}</Tag>
                      {isPrimaryKey && <Tag color="blue">PK</Tag>}
                      {!column.nullable && <Typography.Text type="secondary">非空</Typography.Text>}
                    </Space>
                  )}
                >
                  <ValueInput form={form} column={column} disabled={disabled} />
                </Form.Item>
                {column.nullable && (
                  <Form.Item name={['nulls', column.name]} valuePropName="checked" noStyle>
                    <Checkbox>设为 NULL</Checkbox>
                  </Form.Item>
                )}
                {disabled && <Typography.Text type="secondary" className="tiny-text">主键不可修改</Typography.Text>}
              </div>
            );
          })}
          <Alert type="info" showIcon message="数值与布尔值按字符串提交，由 Worker 按列类型解析；UPDATE 只提交发生变化的非主键列。" />
        </Space>
      </Form>
    </>
  );
}

export function RowEditorDrawer({ open, onClose, ...props }: RowEditorDrawerProps) {
  const [saving, setSaving] = useState(false);
  return (
    <Drawer
      title={props.mode === 'edit' ? '编辑 Kudu 行' : '新增 Kudu 行'}
      open={open}
      onClose={onClose}
      width={580}
      destroyOnHidden
      maskClosable={!saving}
      keyboard={!saving}
      closable={!saving}
      footer={(
        <Space>
          <Button onClick={onClose} disabled={saving}>取消</Button>
          <Button type="primary" htmlType="submit" form="kudu-row-form" loading={saving}>{props.mode === 'edit' ? '保存修改' : '写入行'}</Button>
        </Space>
      )}
    >
      {open && <RowEditorForm key={`${props.mode}-${props.row ? JSON.stringify(props.row) : 'new'}`} {...props} saving={saving} onSavingChange={setSaving} />}
    </Drawer>
  );
}
