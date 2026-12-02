import React from "react";
import {Button,Popconfirm,Space,Table,Tag,Typography} from "antd";
import type {ColumnsType} from "antd/es/table";
import {DeleteOutlined,LinkOutlined,LockOutlined} from "@ant-design/icons";

type Props = {
 users: string[];
 loading: boolean;
 onShowLinks: (username: string) => void;
 onChangePassword: (username: string) => void;
 onDelete: (username: string) => void;
};

export default function UserList({users,loading,onShowLinks,onChangePassword,onDelete}: Props) {
 const columns: ColumnsType<string> = [
  {title:"Логин",dataIndex:"username",key:"username",render:(_,username)=><Typography.Text strong>{username}</Typography.Text>},
  {title:"Статус",render:()=><Tag color="green">Активен</Tag>},
  {title:"Подключение",render:()=><Tag>Данные недоступны</Tag>},
  {title:"Действия",render:(_,username)=><Space wrap>
   <Button size="small" icon={<LinkOutlined/>} onClick={()=>onShowLinks(username)}>Ссылка</Button>
   <Button size="small" icon={<LockOutlined/>} onClick={()=>onChangePassword(username)}>Пароль</Button>
   <Popconfirm title={`Удалить пользователя ${username}?`} onConfirm={()=>onDelete(username)}>
    <Button danger size="small" icon={<DeleteOutlined/>}/>
   </Popconfirm>
  </Space>}
 ];
 return <Table rowKey={username=>username} columns={columns} dataSource={users} loading={loading} pagination={{pageSize:10}} locale={{emptyText:"Пользователей пока нет"}}/>;
}
