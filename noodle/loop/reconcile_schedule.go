package loop

func (l *Loop) ensureScheduleOrderPresent() error {
	injectedOrderID := ""
	if err := l.mutateOrdersState(func(orders *OrdersFile) (bool, error) {
		if hasScheduleOrder(*orders) || hasScheduleBootstrapOrder(*orders) {
			return false, nil
		}
		if l.hasTaskType(scheduleOrderID) {
			orders.Orders = append(orders.Orders, scheduleOrder(l.config, ""))
			injectedOrderID = scheduleOrderID
			return true, nil
		}
		if l.hasTaskType("oops") {
			prependOrder(orders, scheduleBootstrapOopsOrder(l.config))
			injectedOrderID = scheduleBootstrapOrderID
			return true, nil
		}
		orders.Orders = append(orders.Orders, scheduleOrder(l.config, ""))
		injectedOrderID = scheduleOrderID
		return true, nil
	}); err != nil {
		return err
	}
	switch injectedOrderID {
	case scheduleOrderID:
		orders, err := l.currentOrders()
		if err != nil {
			return err
		}
		for _, order := range orders.Orders {
			if order.ID == scheduleOrderID {
				if err := l.trackCanonicalOrder(order); err != nil {
					return err
				}
				break
			}
		}
		l.logger.Info("startup injected schedule order")
	case scheduleBootstrapOrderID:
		orders, err := l.currentOrders()
		if err != nil {
			return err
		}
		for _, order := range orders.Orders {
			if order.ID == scheduleBootstrapOrderID {
				if err := l.trackCanonicalOrder(order); err != nil {
					return err
				}
				break
			}
		}
		l.logger.Info("startup injected schedule bootstrap order")
	}
	return nil
}
