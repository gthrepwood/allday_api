# Endpoints

| Method | Path | Input | Output |
|---|---|---|---|
| GET | /time | none | RFC3339 UTC time |
| GET | /mysetup | none | PNG QR code of server settings |
| POST | /login | {loginname,password} | {AccesToken,Version} |
| POST | /login/google | {id_token} | {AccesToken,Version} |
| POST | /newuser | {token,username,password} | {username} |
| GET | /whoami | auth | {loginname} |
| GET | /users | auth | {users} |
| POST | /authorize | auth, {datastore or list,user,read,write} | {datastore,user,read,write} |
| GET | /openapi.json | none | OpenAPI spec |
| GET | /docs | none | Swagger UI |
| GET | /getdefaults | topic (query) | topic defaults JSON |
| POST | /addkey | auth, {datastore,key,value,id?} | {count} |
| DELETE | /delete | auth, {datastore,key or id} | {deleted} |
| PATCH | /update | auth, {datastore,key,value} | {updated} |
| GET | /get | auth, datastore & key (query) | {values} |
| GET | /getdatastore | auth, datastore (query) | {datastore,rules,records} |
| GET | /setupdatastore | auth, datastore (query) | {datastore,rules} |
| POST | /setupdatastore | auth, {datastore,key_unique?,value_unique?,key_value_unique?} | {datastore,rules} |
| GET | /keysindatastore | auth, datastore (query) | {datastore,keys} |
| GET | /getdatastorews | auth (header or token query) | WebSocket events |
| GET | /settings | auth | settings object |
| POST | /settings | auth, partial settings | settings object |
| GET | /refresh | none | {status:"refreshed"} |
| POST | /datastore/access | {token,datastore,read[],write[]} | {datastore,read,write} |
