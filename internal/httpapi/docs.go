package httpapi

const openAPISpec = `{
  "openapi": "3.0.3",
  "info": {
    "title": "Go Time API",
    "version": "1.0.0"
  },
  "servers": [
    { "url": "/" }
  ],
  "tags": [
    { "name": "Authentication", "description": "Login, user accounts, and authorization" },
    { "name": "Datastore", "description": "Key/value datastore operations" },
    { "name": "Settings", "description": "Server runtime settings and defaults" },
    { "name": "Public", "description": "Endpoints requiring no authentication" }
  ],
  "components": {
    "securitySchemes": {
      "BearerAuth": {
        "type": "http",
        "scheme": "bearer"
      },
      "AccessTokenHeader": {
        "type": "apiKey",
        "in": "header",
        "name": "AccesToken"
      }
    }
  },
  "paths": {
    "/login": {
      "post": {
        "summary": "Log in and receive an access token",
        "tags": ["Authentication"],
        "requestBody": {
          "required": true,
          "content": {
            "application/json": {
              "schema": {
                "type": "object",
                "required": ["loginname", "password"],
                "properties": {
                  "loginname": { "type": "string" },
                  "password": { "type": "string", "format": "password" }
                }
              }
            }
          }
        },
        "responses": {
          "200": {
            "description": "Access token",
            "content": {
              "application/json": {
                "schema": {
                  "type": "object",
                  "required": ["AccesToken"],
                  "properties": {
                    "AccesToken": { "type": "string" }
                  }
                }
              }
            }
          },
          "400": { "description": "Malformed request" },
          "401": { "description": "Invalid credentials" },
          "503": { "description": "No login accounts are configured" }
        }
      }
    },
    "/login/google": {
      "post": {
        "summary": "Log in with a Google ID token and receive an access token",
        "tags": ["Authentication"],
        "requestBody": {
          "required": true,
          "content": {
            "application/json": {
              "schema": {
                "type": "object",
                "required": ["id_token"],
                "properties": {
                  "id_token": { "type": "string" }
                }
              }
            }
          }
        },
        "responses": {
          "200": {
            "description": "Access token",
            "content": {
              "application/json": {
                "schema": {
                  "type": "object",
                  "required": ["AccesToken"],
                  "properties": {
                    "AccesToken": { "type": "string" }
                  }
                }
              }
            }
          },
          "400": { "description": "Malformed request" },
          "401": { "description": "Invalid Google ID token" },
          "503": { "description": "No login accounts are configured" }
        }
      }
    },
    "/newuser": {
      "post": {
        "summary": "Create a login account using the local admin token",
        "tags": ["Authentication"],
        "requestBody": {
          "required": true,
          "content": {
            "application/json": {
              "schema": {
                "type": "object",
                "required": ["token", "username", "password"],
                "properties": {
                  "token": { "type": "string" },
                  "username": { "type": "string" },
                  "password": { "type": "string", "format": "password" }
                }
              }
            }
          }
        },
        "responses": {
          "201": { "description": "User created" },
          "400": { "description": "Malformed request" },
          "401": { "description": "Invalid local admin token" },
          "409": { "description": "Username already exists" },
          "500": { "description": "Account could not be saved" }
        }
      }
    },
    "/time": {
      "get": {
        "summary": "Get the current UTC time",
        "tags": ["Public"],
        "responses": {
          "200": {
            "description": "Current time in RFC 3339 format",
            "content": {
              "text/plain": {
                "schema": { "type": "string", "format": "date-time" }
              }
            }
          },
          "405": { "description": "Method not allowed" }
        }
      }
    },
    "/mysetup": {
      "get": {
        "summary": "Get server settings QR code",
        "tags": ["Settings"],
        "responses": {
          "200": {
            "description": "PNG QR code of server settings",
            "content": {
              "image/png": {
                "schema": { "type": "string", "format": "binary" }
              }
            }
          },
          "405": { "description": "Method not allowed" }
        }
      }
    },
    "/robots.txt": {
      "get": {
        "summary": "Robots exclusion policy",
        "tags": ["Public"],
        "responses": {
          "200": {
            "description": "robots.txt content disallowing crawler access to sensitive paths",
            "content": {
              "text/plain": {
                "schema": { "type": "string" }
              }
            }
          },
          "405": { "description": "Method not allowed" }
        }
      }
    },
    "/whoami": {
      "get": {
        "summary": "Get the logged-in username",
        "tags": ["Authentication"],
        "security": [
          { "BearerAuth": [] },
          { "AccessTokenHeader": [] }
        ],
        "responses": {
          "200": {
            "description": "Authenticated user",
            "content": {
              "application/json": {
                "schema": {
                  "type": "object",
                  "required": ["loginname"],
                  "properties": {
                    "loginname": { "type": "string" }
                  }
                }
              }
            }
          },
          "401": { "description": "Missing, invalid, or expired token" }
        }
      }
    },
    "/users": {
      "get": {
        "summary": "List all registered usernames",
        "tags": ["Authentication"],
        "security": [
          { "BearerAuth": [] },
          { "AccessTokenHeader": [] }
        ],
        "responses": {
          "200": {
            "description": "Registered users",
            "content": {
              "application/json": {
                "schema": {
                  "type": "object",
                  "required": ["users"],
                  "properties": {
                    "users": { "type": "array", "items": { "type": "string" } }
                  }
                }
              }
            }
          },
          "401": { "description": "Missing, invalid, or expired token" }
        }
      }
    },
    "/db": {
      "get": {
        "summary": "Dump all records and authorizations (admin token required)",
        "tags": ["Authentication"],
        "security": [
          { "BearerAuth": [] },
          { "AccessTokenHeader": [] }
        ],
        "requestBody": {
          "required": false,
          "content": {
            "application/json": {
              "schema": {
                "type": "object",
                "properties": {
                  "token": { "type": "string" }
                }
              }
            }
          }
        },
        "responses": {
          "200": { "description": "Plain-text table of records and access grants" },
          "401": { "description": "Invalid or missing admin token" },
          "405": { "description": "Method not allowed" }
        }
      }
    },
    "/addkey": {
      "post": {
        "summary": "Add a key/value pair to a datastore",
        "tags": ["Datastore"],
        "security": [
          { "BearerAuth": [] },
          { "AccessTokenHeader": [] }
        ],
        "requestBody": {
          "required": true,
          "content": {
            "application/json": {
              "schema": {
                "type": "object",
                "required": ["datastore", "key", "value"],
                "properties": {
                  "datastore": { "type": "string" },
                  "key": { "type": "string" },
                  "value": { "type": "string" },
                  "id": { "type": "string", "description": "Optional record ID; auto-generated if omitted" }
                }
              }
            }
          }
        },
        "responses": {
          "201": {
            "description": "Key stored",
            "content": {
              "application/json": {
                "schema": {
                  "type": "object",
                  "required": ["count"],
                  "properties": {
                    "count": { "type": "integer" }
                  }
                }
              }
            }
          },
          "400": { "description": "Malformed request" },
          "401": { "description": "Missing, invalid, or expired token" },
          "500": { "description": "Key could not be stored" }
        }
      }
    },
    "/delete": {
      "delete": {
        "summary": "Delete a key from a datastore",
        "tags": ["Datastore"],
        "security": [
          { "BearerAuth": [] },
          { "AccessTokenHeader": [] }
        ],
        "requestBody": {
          "required": true,
          "content": {
            "application/json": {
              "schema": {
                "type": "object",
                "required": ["datastore", "key"],
                "properties": {
                  "datastore": { "type": "string" },
                  "key": { "type": "string" }
                }
              }
            }
          }
        },
        "responses": {
          "200": {
            "description": "Key deleted",
            "content": {
              "application/json": {
                "schema": {
                  "type": "object",
                  "required": ["deleted"],
                  "properties": {
                    "deleted": { "type": "integer" }
                  }
                }
              }
            }
          },
          "400": { "description": "Malformed request" },
          "401": { "description": "Missing, invalid, or expired token" },
          "500": { "description": "Key could not be deleted" }
        }
      }
    },
    "/update": {
      "patch": {
        "summary": "Update the value of an existing key in a datastore",
        "tags": ["Datastore"],
        "security": [
          { "BearerAuth": [] },
          { "AccessTokenHeader": [] }
        ],
        "requestBody": {
          "required": true,
          "content": {
            "application/json": {
              "schema": {
                "type": "object",
                "required": ["datastore", "key", "value"],
                "properties": {
                  "datastore": { "type": "string" },
                  "key": { "type": "string" },
                  "value": { "type": "string" }
                }
              }
            }
          }
        },
        "responses": {
          "200": {
            "description": "Key updated",
            "content": {
              "application/json": {
                "schema": {
                  "type": "object",
                  "required": ["updated"],
                  "properties": {
                    "updated": { "type": "integer" }
                  }
                }
              }
            }
          },
          "400": { "description": "Malformed request" },
          "401": { "description": "Missing, invalid, or expired token" },
          "500": { "description": "Key could not be updated" }
        }
      }
    },
    "/get": {
      "get": {
        "summary": "Get values for a key from a datastore",
        "tags": ["Datastore"],
        "security": [
          { "BearerAuth": [] },
          { "AccessTokenHeader": [] }
        ],
        "parameters": [
          { "name": "datastore", "in": "query", "required": true, "schema": { "type": "string" } },
          { "name": "key", "in": "query", "required": true, "schema": { "type": "string" } }
        ],
        "responses": {
          "200": {
            "description": "Stored values",
            "content": {
              "application/json": {
                "schema": {
                  "type": "object",
                  "required": ["values"],
                  "properties": {
                    "values": { "type": "array", "items": { "type": "string" } }
                  }
                }
              }
            }
          },
          "400": { "description": "Malformed request" },
          "401": { "description": "Missing, invalid, or expired token" },
          "500": { "description": "Value could not be read" }
        }
      }
    },
    "/getdatastore": {
      "get": {
        "summary": "Get all records for a datastore",
        "tags": ["Datastore"],
        "security": [
          { "BearerAuth": [] },
          { "AccessTokenHeader": [] }
        ],
        "parameters": [
          { "name": "datastore", "in": "query", "required": true, "schema": { "type": "string" } }
        ],
        "responses": {
          "200": {
            "description": "Datastore records",
            "content": {
              "application/json": {
                "schema": {
                  "type": "object",
                  "required": ["datastore", "records"],
                  "properties": {
                    "datastore": { "type": "string" },
                    "records": {
                      "type": "array",
                      "items": {
                        "type": "object",
                        "required": ["id", "key", "value", "added_at"],
                        "properties": {
                          "id": { "type": "string" },
                          "key": { "type": "string" },
                          "value": { "type": "string" },
                          "added_at": { "type": "string", "format": "date-time" }
                        }
                      }
                    }
                  }
                }
              }
            }
          },
          "400": { "description": "Malformed request" },
          "401": { "description": "Missing, invalid, or expired token" },
          "500": { "description": "Datastore could not be read" }
        }
      }
    },
    "/getdefaults": {
      "get": {
        "summary": "Get common defaults for a topic",
        "tags": ["Settings"],
        "parameters": [
          { "name": "topic", "in": "query", "required": true, "schema": { "type": "string" } }
        ],
        "responses": {
          "200": {
            "description": "Common defaults for the requested topic",
            "content": {
              "application/json": {
                "schema": { "type": "object" }
              }
            }
          },
          "400": { "description": "Missing or invalid topic" },
          "404": { "description": "Defaults not found for topic" },
          "405": { "description": "Method not allowed" }
        }
      }
    },
    "/setupdatastore": {
      "post": {
        "summary": "Configure uniqueness rules for a datastore",
        "tags": ["Datastore"],
        "security": [
          { "BearerAuth": [] },
          { "AccessTokenHeader": [] }
        ],
        "requestBody": {
          "required": true,
          "content": {
            "application/json": {
              "schema": {
                "type": "object",
                "required": ["datastore"],
                "properties": {
                  "datastore": { "type": "string" },
                  "key_unique": { "type": "boolean" },
                  "value_unique": { "type": "boolean" },
                  "key_value_unique": { "type": "boolean" }
                }
              }
            }
          }
        },
        "responses": {
          "200": {
            "description": "Datastore rules configured",
            "content": {
              "application/json": {
                "schema": {
                  "type": "object",
                  "required": ["datastore", "rules"],
                  "properties": {
                    "datastore": { "type": "string" },
                    "rules": {
                      "type": "object",
                      "properties": {
                        "key_unique": { "type": "boolean" },
                        "value_unique": { "type": "boolean" },
                        "key_value_unique": { "type": "boolean" }
                      }
                    }
                  }
                }
              }
            }
          },
          "400": { "description": "Malformed request" },
          "401": { "description": "Missing, invalid, or expired token" },
          "500": { "description": "Datastore rules could not be saved" }
        }
      },
      "get": {
        "summary": "Get the uniqueness rules configured for a datastore",
        "tags": ["Datastore"],
        "security": [
          { "BearerAuth": [] },
          { "AccessTokenHeader": [] }
        ],
        "parameters": [
          { "name": "datastore", "in": "query", "required": true, "schema": { "type": "string" } }
        ],
        "responses": {
          "200": {
            "description": "Datastore rules",
            "content": {
              "application/json": {
                "schema": {
                  "type": "object",
                  "required": ["datastore", "rules"],
                  "properties": {
                    "datastore": { "type": "string" },
                    "rules": {
                      "type": "object",
                      "properties": {
                        "key_unique": { "type": "boolean" },
                        "value_unique": { "type": "boolean" },
                        "key_value_unique": { "type": "boolean" }
                      }
                    }
                  }
                }
              }
            }
          },
          "400": { "description": "Malformed request" },
          "401": { "description": "Missing, invalid, or expired token" },
          "500": { "description": "Datastore rules could not be read" }
        }
      }
    },
    "/keysindatastore": {
      "get": {
        "summary": "Get all unique keys in a datastore",
        "tags": ["Datastore"],
        "security": [
          { "BearerAuth": [] },
          { "AccessTokenHeader": [] }
        ],
        "parameters": [
          { "name": "datastore", "in": "query", "required": true, "schema": { "type": "string" } }
        ],
        "responses": {
          "200": {
            "description": "Unique keys in datastore",
            "content": {
              "application/json": {
                "schema": {
                  "type": "object",
                  "required": ["datastore", "keys"],
                  "properties": {
                    "datastore": { "type": "string" },
                    "keys": { "type": "array", "items": { "type": "string" } }
                  }
                }
              }
            }
          },
          "400": { "description": "Malformed request" },
          "401": { "description": "Missing, invalid, or expired token" },
          "500": { "description": "Keys could not be read" }
        }
      }
    },
    "/authorize": {
      "post": {
        "summary": "Grant a user read/write access to a datastore or key",
        "tags": ["Authentication"],
        "security": [
          { "BearerAuth": [] },
          { "AccessTokenHeader": [] }
        ],
        "requestBody": {
          "required": true,
          "content": {
            "application/json": {
              "schema": {
                "type": "object",
                "required": ["datastore", "user", "read", "write"],
                "properties": {
                  "datastore": { "type": "string" },
                  "list": { "type": "string", "description": "Alternative to datastore" },
                  "key": { "type": "string", "description": "Optional key for key-level grants" },
                  "user": { "type": "string" },
                  "read": { "type": "boolean" },
                  "write": { "type": "boolean" }
                }
              }
            }
          }
        },
        "responses": {
          "200": {
            "description": "Access granted",
            "content": {
              "application/json": {
                "schema": {
                  "type": "object",
                  "required": ["datastore", "user", "read", "write"],
                  "properties": {
                    "datastore": { "type": "string" },
                    "key": { "type": "string" },
                    "user": { "type": "string" },
                    "read": { "type": "boolean" },
                    "write": { "type": "boolean" }
                  }
                }
              }
            }
          },
          "400": { "description": "Malformed request" },
          "401": { "description": "Missing, invalid, or expired token" },
          "500": { "description": "Authorization could not be saved" }
        }
      },
      "delete": {
        "summary": "Revoke a user's access to a datastore or key",
        "tags": ["Authentication"],
        "security": [
          { "BearerAuth": [] },
          { "AccessTokenHeader": [] }
        ],
        "requestBody": {
          "required": true,
          "content": {
            "application/json": {
              "schema": {
                "type": "object",
                "required": ["datastore", "user"],
                "properties": {
                  "datastore": { "type": "string" },
                  "list": { "type": "string", "description": "Alternative to datastore" },
                  "key": { "type": "string", "description": "Optional key for key-level revocation" },
                  "user": { "type": "string" }
                }
              }
            }
          }
        },
        "responses": {
          "200": {
            "description": "Access revoked",
            "content": {
              "application/json": {
                "schema": {
                  "type": "object",
                  "required": ["datastore", "user"],
                  "properties": {
                    "datastore": { "type": "string" },
                    "key": { "type": "string" },
                    "user": { "type": "string" }
                  }
                }
              }
            }
          },
          "400": { "description": "Malformed request" },
          "401": { "description": "Missing, invalid, or expired token" },
          "500": { "description": "Authorization could not be removed" }
        }
      }
    },
    "/rename": {
      "post": {
        "summary": "Rename a key in a datastore",
        "tags": ["Datastore"],
        "security": [
          { "BearerAuth": [] },
          { "AccessTokenHeader": [] }
        ],
        "requestBody": {
          "required": true,
          "content": {
            "application/json": {
              "schema": {
                "type": "object",
                "required": ["datastore", "old_key", "new_key"],
                "properties": {
                  "datastore": { "type": "string" },
                  "old_key": { "type": "string" },
                  "new_key": { "type": "string" }
                }
              }
            }
          }
        },
        "responses": {
          "200": {
            "description": "Key renamed",
            "content": {
              "application/json": {
                "schema": {
                  "type": "object",
                  "required": ["updated"],
                  "properties": {
                    "updated": { "type": "integer" }
                  }
                }
              }
            }
          },
          "400": { "description": "Malformed request" },
          "401": { "description": "Missing, invalid, or expired token" },
          "403": { "description": "Write access denied" },
          "409": { "description": "New key already exists" },
          "500": { "description": "Key could not be renamed" }
        }
      }
    },
    "/getdatastorews": {
      "get": {
        "summary": "WebSocket stream of datastore changes",
        "tags": ["Datastore"],
        "description": "Subscribes to real-time datastore change events (add/delete) over WebSocket. Authenticate via the Authorization: Bearer header or the token query parameter.",
        "security": [
          { "BearerAuth": [] },
          { "AccessTokenHeader": [] }
        ],
        "parameters": [
          { "name": "token", "in": "query", "required": false, "schema": { "type": "string" } }
        ],
        "responses": {
          "101": { "description": "Switching Protocols to WebSocket" },
          "401": { "description": "Missing, invalid, or expired token" }
        }
      }
    },
    "/settings": {
      "get": {
        "summary": "Get the current runtime settings",
        "tags": ["Settings"],
        "security": [
          { "BearerAuth": [] },
          { "AccessTokenHeader": [] }
        ],
        "responses": {
          "200": {
            "description": "Current settings",
            "content": {
              "application/json": {
                "schema": {
                  "type": "object",
                  "properties": {
                    "port": { "type": "integer" },
                    "admin_url": { "type": "string" },
                    "upstream_addr": { "type": "string" },
                    "upstream_id": { "type": "string" },
                    "log_requests": { "type": "boolean" }
                  }
                }
              }
            }
          },
          "401": { "description": "Missing, invalid, or expired token" }
        }
      },
      "post": {
        "summary": "Update runtime settings",
        "tags": ["Settings"],
        "security": [
          { "BearerAuth": [] },
          { "AccessTokenHeader": [] }
        ],
        "requestBody": {
          "required": true,
          "content": {
            "application/json": {
              "schema": {
                "type": "object",
                "properties": {
                  "port": { "type": "integer" },
                  "admin_url": { "type": "string" },
                  "upstream_addr": { "type": "string" },
                  "upstream_id": { "type": "string" },
                  "log_requests": { "type": "boolean" }
                }
              }
            }
          }
        },
        "responses": {
          "200": {
            "description": "Updated settings",
            "content": {
              "application/json": {
                "schema": {
                  "type": "object",
                  "properties": {
                    "port": { "type": "integer" },
                    "admin_url": { "type": "string" },
                    "upstream_addr": { "type": "string" },
                    "upstream_id": { "type": "string" },
                    "log_requests": { "type": "boolean" }
                  }
                }
              }
            }
          },
          "400": { "description": "Malformed request or invalid port" },
          "401": { "description": "Missing, invalid, or expired token" },
          "500": { "description": "Settings could not be saved" }
        }
      }
    },
    "/refresh": {
      "get": {
        "summary": "Refresh settings and invalidate caches",
        "tags": ["Settings"],
        "security": [{ "BearerAuth": [] }, { "AccessTokenHeader": [] }],
        "description": "Forces an immediate re-read of settings.json from disk and invalidates both the settings cache and the datastore read cache",
        "responses": {
          "200": {
            "description": "Caches refreshed",
            "content": {
              "application/json": {
                "schema": {
                  "type": "object",
                  "properties": {
                    "status": { "type": "string" }
                  }
                }
              }
            }
          }
        }
      }
    },
    "/datastore/access": {
      "post": {
        "summary": "Update datastore read/write access lists",
        "tags": ["Datastore"],
        "description": "Replaces the read and write access lists for a datastore. Requires admin token.",
        "security": [],
        "requestBody": {
          "required": true,
          "content": {
            "application/json": {
              "schema": {
                "type": "object",
                "properties": {
                  "token": { "type": "string" },
                  "datastore": { "type": "string" },
                  "read": { "type": "array", "items": { "type": "string" } },
                  "write": { "type": "array", "items": { "type": "string" } }
                },
                "required": ["token", "datastore"]
              }
            }
          }
        },
        "responses": {
          "200": {
            "description": "Access lists updated",
            "content": {
              "application/json": {
                "schema": {
                  "type": "object",
                  "properties": {
                    "datastore": { "type": "string" },
                    "read": { "type": "array", "items": { "type": "string" } },
                    "write": { "type": "array", "items": { "type": "string" } }
                  }
                }
              }
            }
          },
          "400": { "description": "Malformed request" },
          "401": { "description": "Invalid admin token" },
          "500": { "description": "Access lists could not be updated" }
        }
      },
      "get": {
        "summary": "Get read/write access grants for a datastore and key",
        "tags": ["Datastore"],
        "security": [
          { "BearerAuth": [] },
          { "AccessTokenHeader": [] }
        ],
        "parameters": [
          { "name": "datastore", "in": "query", "required": true, "schema": { "type": "string" } },
          { "name": "key", "in": "query", "required": false, "schema": { "type": "string" } }
        ],
        "responses": {
          "200": {
            "description": "Access grants",
            "content": {
              "application/json": {
                "schema": {
                  "type": "object",
                  "required": ["datastore", "read", "write"],
                  "properties": {
                    "datastore": { "type": "string" },
                    "read": { "type": "array", "items": { "type": "string" } },
                    "write": { "type": "array", "items": { "type": "string" } }
                  }
                }
              }
            }
          },
          "400": { "description": "Malformed request" },
          "401": { "description": "Missing, invalid, or expired token" },
          "500": { "description": "Access grants could not be read" }
        }
      }
    }
  }
}`

const swaggerPage = `<!doctype html>
<html lang="en">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width, initial-scale=1">
  <title>Go Time API - Swagger UI</title>
  <link rel="stylesheet" href="https://unpkg.com/swagger-ui-dist@5/swagger-ui.css">
</head>
<body>
  <div id="swagger-ui"></div>
  <script src="https://unpkg.com/swagger-ui-dist@5/swagger-ui-bundle.js"></script>
  <script>
    window.onload = () => SwaggerUIBundle({ url: "/openapi.json", dom_id: "#swagger-ui" });
  </script>
</body>
</html>`
