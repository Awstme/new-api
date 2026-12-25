package router

func init() {
	accessTokenExemptRoutes = append(accessTokenExemptRoutes,
		"POST /api/alipay/notify",
		"GET /api/alipay/return",
	)
}
