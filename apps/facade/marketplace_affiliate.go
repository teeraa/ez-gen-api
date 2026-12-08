package facade

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/ez-gen/ez-gen-api/apps/dto"
	"github.com/ez-gen/ez-gen-api/apps/models"
	"github.com/google/uuid"
)

// Affiliate links: a creator's tracking links for a product, kept apart from the product (one
// product can have several). URLs are stored exactly as the affiliate program gave them.

const maxMarketplaceLinks = 20

type MarketplaceLinkInput struct {
	Platform, URL, Label string
}

func marketplaceRate(bps *int) *float64 {
	if bps == nil {
		return nil
	}
	r := float64(*bps) / 100
	return &r
}

func marketplaceOptionalTime(t *time.Time) *string {
	if t == nil {
		return nil
	}
	s := libraryTime(*t)
	return &s
}

func marketplaceLinkDTO(l models.MarketplaceAffiliateLink) dto.MarketplaceAffiliateLinkDTO {
	return dto.MarketplaceAffiliateLinkDTO{ID: l.ID.String(), ProductID: l.ProductID.String(), Platform: l.Platform, URL: l.AffiliateURL,
		Label: l.Label, Status: l.Status, CreatedAt: libraryTime(l.CreatedAt)}
}

func marketplaceLinksDTO(rows []models.MarketplaceAffiliateLink) []dto.MarketplaceAffiliateLinkDTO {
	out := make([]dto.MarketplaceAffiliateLinkDTO, 0, len(rows))
	for _, l := range rows {
		out = append(out, marketplaceLinkDTO(l))
	}
	return out
}

// affiliateProduct loads a product of one of the user's affiliate shops; ErrValidation for a
// seller's product (it has no affiliate links).
func (f *MarketplaceFacade) affiliateProduct(ctx context.Context, productID, userID string) (*models.MarketplaceProduct, uuid.UUID, error) {
	p, uid, err := f.product(ctx, productID, userID)
	if err != nil {
		return nil, uuid.Nil, err
	}
	shop, err := f.repo.FindShop(ctx, p.ShopID, uid)
	if err != nil {
		return nil, uuid.Nil, libraryRepoErr("find shop", err)
	}
	if marketplaceShopKind(shop.Kind) != marketplaceKindAffiliate {
		return nil, uuid.Nil, ErrValidation
	}
	return p, uid, nil
}

func (f *MarketplaceFacade) ListLinks(ctx context.Context, productID, userID string) ([]dto.MarketplaceAffiliateLinkDTO, error) {
	p, uid, err := f.affiliateProduct(ctx, productID, userID)
	if err != nil {
		return nil, err
	}
	rows, err := f.repo.ListLinks(ctx, p.ID, uid)
	if err != nil {
		return nil, fmt.Errorf("list links: %w", err)
	}
	return marketplaceLinksDTO(rows), nil
}

func (f *MarketplaceFacade) CreateLink(ctx context.Context, productID, userID string, in MarketplaceLinkInput) (*dto.MarketplaceAffiliateLinkDTO, error) {
	p, uid, err := f.affiliateProduct(ctx, productID, userID)
	if err != nil {
		return nil, err
	}
	if !marketplacePlatform(in.Platform) {
		return nil, ErrValidation
	}
	u, err := marketplaceURL(in.URL)
	if err != nil || u == "" {
		return nil, ErrValidation
	}
	rows, err := f.repo.ListLinks(ctx, p.ID, uid)
	if err != nil {
		return nil, fmt.Errorf("list links: %w", err)
	}
	if len(rows) >= maxMarketplaceLinks {
		return nil, ErrMarketplaceLimit
	}
	l := &models.MarketplaceAffiliateLink{UserID: uid, ProductID: p.ID, Platform: in.Platform, AffiliateURL: u,
		Label: marketplaceClip(strings.Join(strings.Fields(in.Label), " "), 60), Status: "active"}
	if err := f.repo.CreateLink(ctx, l); err != nil {
		return nil, fmt.Errorf("create link: %w", err)
	}
	d := marketplaceLinkDTO(*l)
	return &d, nil
}

func (f *MarketplaceFacade) DeleteLink(ctx context.Context, id, userID string) error {
	lid, uid, err := libraryIDs(id, userID)
	if err != nil {
		return err
	}
	return libraryRepoErr("delete link", f.repo.DeleteLink(ctx, lid, uid))
}
