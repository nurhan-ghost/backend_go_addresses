env "local" {
  src = "file://db/schema.sql"
  url = "postgres://postgres:@localhost:5432/users?sslmode=disable"
}